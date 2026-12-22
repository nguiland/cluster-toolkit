package forgejo

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/infra"
	corev1 "k8s.io/api/core/v1"
)

func testSecretClient(t *testing.T) (Client, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("test kubectl uses a shell script")
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "kubectl")
	script := `#!/bin/sh
case "$1 $2 $3" in
  "get secret forgejo-docker-config")
    if [ -n "$TEST_BOOTSTRAP_SECRET" ]; then
      printf '%s' "$TEST_BOOTSTRAP_SECRET"
    else
      exit 1
    fi ;;
  "get secret forgejo-admin") printf '%s' "$TEST_ADMIN_SECRET" ;;
  "get secret root-ca-public") printf '%s' "$TEST_CA_SECRET" ;;
  "get configmap env-settings")
    case "$*" in
      *IMAGE_REGISTRY_HOST*) printf registry.example ;;
      *IMAGE_REGISTRY_PORT*) printf 5000 ;;
      *) exit 1 ;;
    esac ;;
  apply*) /bin/cat > "$TEST_MANIFEST" ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(dir, "manifest.json")
	t.Setenv("TEST_MANIFEST", manifest)
	t.Setenv("TEST_BOOTSTRAP_SECRET", "")
	return Client{Runner: execx.Runner{Kubectl: path}}, manifest
}

func TestEnsureBootstrapCredentials_AdminSecretIsPresent_ApplyDockerConfigWithDecodedCredentials(t *testing.T) {
	client, manifestPath := testSecretClient(t)
	t.Setenv("TEST_ADMIN_SECRET", `{"data":{"username":"dXNlcg==","password":"cGFzcw=="}}`)

	if err := client.EnsureBootstrapCredentials(context.Background(), "platform", "bootstrap"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}

	var manifest map[string]any
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	dockerConfig := `{"auths":{"registry.example:5000":{"auth":"dXNlcjpwYXNz"}}}`
	want := map[string]any{
		"apiVersion": "v1",
		"kind":       "Secret",
		"metadata": map[string]any{
			"name":        infra.SecretForgejoDockerConfig,
			"namespace":   "bootstrap",
			"annotations": map[string]any{infra.AnnotationBootstrapNamespace: "bootstrap"},
		},
		"type": string(corev1.SecretTypeDockerConfigJson),
		"data": map[string]any{corev1.DockerConfigJsonKey: base64.StdEncoding.EncodeToString([]byte(dockerConfig))},
	}
	if !reflect.DeepEqual(manifest, want) {
		t.Fatalf("Unexpected applied manifest: got %s, want %#v", data, want)
	}
}

func TestEnsureBootstrapCredentials_SecretOwnershipVaries_RespectControllerAndBootstrapMarker(t *testing.T) {
	tests := []struct {
		name      string
		secret    string
		wantApply bool
		wantError bool
	}{
		{"ControllerOwned", `{"metadata":{"ownerReferences":[{"kind":"ForgejoRegistryCredentials","name":"registry","controller":true}]}}`, false, false},
		{"NotControllerOwned", `{"metadata":{"ownerReferences":[{"kind":"ForgejoRegistryCredentials","name":"registry","controller":false}]}}`, false, true},
		{"ControllerUnset", `{"metadata":{"ownerReferences":[{"kind":"ForgejoRegistryCredentials","name":"registry"}]}}`, false, true},
		{"BootstrapMarked", `{"metadata":{"annotations":{"registry.nguiland.org/bootstrap-namespace":"bootstrap"}}}`, true, false},
		{"InvalidMetadata", `{"metadata":{"creationTimestamp":"invalid","ownerReferences":[{"kind":"ForgejoRegistryCredentials","name":"registry","controller":true}]}}`, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, manifestPath := testSecretClient(t)
			t.Setenv("TEST_BOOTSTRAP_SECRET", tt.secret)
			t.Setenv("TEST_ADMIN_SECRET", `{"data":{"username":"dXNlcg==","password":"cGFzcw=="}}`)
			err := client.EnsureBootstrapCredentials(context.Background(), "platform", "bootstrap")
			if (err != nil) != tt.wantError {
				t.Fatalf("Unexpected error: %v", err)
			}
			_, err = os.Stat(manifestPath)
			if tt.wantApply && err != nil {
				t.Fatalf("Expected manifest to be applied: %v", err)
			}
			if !tt.wantApply && !os.IsNotExist(err) {
				t.Fatalf("Expected no manifest to be applied: %v", err)
			}
		})
	}
}

func TestAdminCredentials_SecretDataIsInvalid_ReturnError(t *testing.T) {
	client, _ := testSecretClient(t)
	tests := []struct {
		name   string
		secret string
		want   string
	}{
		{"InvalidBase64", `{"data":{"username":"%%%","password":"cGFzcw=="}}`, "Unable to parse Forgejo administrator credentials"},
		{"MissingPassword", `{"data":{"username":"dXNlcg=="}}`, "Forgejo administrator credentials are missing"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("TEST_ADMIN_SECRET", tt.secret)
			_, _, err := client.adminCredentials(context.Background(), "bootstrap")
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Expected error containing %q, got %v", tt.want, err)
			}
		})
	}
}

func TestAppendRootCA_SecretContainsCertificate_AddDecodedCertificate(t *testing.T) {
	client, _ := testSecretClient(t)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	secret, err := json.Marshal(corev1.Secret{Data: map[string][]byte{keyRootCACertificate: certificate}})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_CA_SECRET", string(secret))

	roots := x509.NewCertPool()
	if err := client.appendRootCA(context.Background(), roots); err != nil {
		t.Fatal(err)
	}
	if _, err := cert.Verify(x509.VerifyOptions{Roots: roots}); err != nil {
		t.Fatalf("Expected certificate to be trusted: %v", err)
	}
}
