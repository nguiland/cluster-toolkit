package flux

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func TestSuspension_ResourceIsAlreadySuspendedOrRecreated_PreserveSuspensionAndRejectReplacement(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test kubectl uses a shell script")
	}
	for _, resourceType := range []resource.Type{resource.TypeHelmRelease, resource.TypeKustomization} {
		t.Run(string(resourceType), func(t *testing.T) {
			testSuspension(t, resourceType)
		})
	}
}

func testSuspension(t *testing.T, resourceType resource.Type) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("SUSPENSION_TEST_DIR", dir)
	t.Setenv("SUSPENSION_TEST_TYPE", string(resourceType))
	path := filepath.Join(dir, "kubectl")
	script := `#!/bin/sh
if [ "$2" != "$SUSPENSION_TEST_TYPE" ]; then
  echo "unexpected resource type $2" >&2
  exit 1
fi
case "$1" in
  get)
    uid=$(cat "$SUSPENSION_TEST_DIR/uid")
    suspended=$(cat "$SUSPENSION_TEST_DIR/suspended")
    printf '{"metadata":{"uid":"%s","resourceVersion":"42"},"spec":{"suspend":%s}}\n' "$uid" "$suspended"
    ;;
  patch)
    case "$*" in
      *'--type json'*)
        case "$*" in
          *'"path":"/metadata/uid","value":"original"'*'"path":"/metadata/resourceVersion","value":"42"'*) ;;
          *) echo "missing patch preconditions" >&2; exit 1 ;;
        esac ;;
    esac
    case "$*" in
      *'"path":"/spec/suspend","value":true'*)
        printf true > "$SUSPENSION_TEST_DIR/suspended"
        printf 'suspend\n' >> "$SUSPENSION_TEST_DIR/changes" ;;
      *'"path":"/spec/suspend","value":false'*)
        printf false > "$SUSPENSION_TEST_DIR/suspended"
        printf 'resume\n' >> "$SUSPENSION_TEST_DIR/changes" ;;
      *) printf 'reconcile\n' >> "$SUSPENSION_TEST_DIR/changes" ;;
    esac
    ;;
  annotate)
    case "$*" in
      *'reconcile.fluxcd.io/requestedAt='*) printf 'reconcile\n' >> "$SUSPENSION_TEST_DIR/changes" ;;
      *) echo "missing reconciliation annotation: $*" >&2; exit 1 ;;
    esac
    ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	write := func(name, value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("uid", "original")
	write("suspended", "true")
	client := New(execx.Runner{Kubectl: path})
	ref := resource.NewReference("platform", "consumer", resourceType)
	uid, err := client.Suspend(context.Background(), ref)
	if err != nil || uid != "" {
		t.Fatalf("already suspended: uid = %q, error = %v", uid, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "changes")); !os.IsNotExist(err) {
		t.Fatalf("already-suspended resource was patched: %v", err)
	}

	write("suspended", "false")
	uid, err = client.Suspend(context.Background(), ref)
	if err != nil || uid != "original" {
		t.Fatalf("suspend: uid = %q, error = %v", uid, err)
	}
	write("uid", "replacement")
	if err := client.Resume(context.Background(), ref, uid); err == nil || !strings.Contains(err.Error(), "identity changed") {
		t.Fatalf("replacement resource: error = %v", err)
	}
	write("uid", "original")
	if err := client.Resume(context.Background(), ref, uid); err != nil {
		t.Fatal(err)
	}

	changes, err := os.ReadFile(filepath.Join(dir, "changes"))
	if err != nil || string(changes) != "suspend\nresume\nreconcile\n" {
		t.Fatalf("changes = %q, error = %v", changes, err)
	}

}

func TestSuspend_ResourceTypeIsUnsupported_ReturnErrorBeforeQuery(t *testing.T) {
	client := New(execx.Runner{Kubectl: filepath.Join(t.TempDir(), "missing-kubectl")})
	ref := resource.NewReference("platform", "secret", resource.TypeSecret)
	if _, err := client.Suspend(context.Background(), ref); err == nil || !strings.Contains(err.Error(), "Unsupported Flux dependent resource type") {
		t.Fatalf("error = %v, want unsupported resource type", err)
	}
}
