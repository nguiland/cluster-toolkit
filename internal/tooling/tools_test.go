package tooling

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nguiland/cluster-toolkit/internal/toolname"
)

func TestVersionChecks_CommandFails_ReturnError(t *testing.T) {
	requireShell(t)
	dir := t.TempDir()
	script := "#!/bin/sh\nprintf 'command failed\\n' >&2\nexit 1\n"
	kubectl := writeExecutable(t, dir, "kubectl", script)
	writeExecutable(t, dir, "kubeadm", script)
	t.Setenv("PATH", dir)

	tests := []struct {
		name   string
		prefix string
		run    func() error
	}{
		{"Kubernetes server", "Could not query the Kubernetes server version", func() error {
			_, err := kubernetesVersion(context.Background(), kubectl)
			return err
		}},
		{"kubeadm", "Could not determine the kubeadm version", func() error {
			return CheckKubeadmVersion(context.Background())
		}},
		{"tool", "Could not determine the kubectl version", func() error {
			_, err := toolVersion(context.Background(), toolname.Kubectl, kubectl)
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.run()
			if err == nil || !strings.HasPrefix(err.Error(), tt.prefix+": ") || !strings.Contains(err.Error(), "command failed") {
				t.Fatalf("error = %v; want prefix %q and command stderr", err, tt.prefix)
			}
		})
	}
}

func TestVersionChecks_KubectlVersionResponsesContainFullInfo_ParseClientAndServerVersions(t *testing.T) {
	requireShell(t)
	script := `#!/bin/sh
printf '%s' "$TEST_VERSION_RESPONSE"
`
	path := writeExecutable(t, t.TempDir(), "kubectl", script)
	t.Setenv("TEST_VERSION_RESPONSE", `{"clientVersion":{"major":"1","minor":"37","gitVersion":"v1.37.2","gitCommit":"abc","platform":"linux/amd64"},"serverVersion":{"major":"1","minor":"38","gitVersion":"v1.38.1","gitCommit":"def","platform":"linux/amd64"}}`)

	client, err := toolVersion(context.Background(), toolname.Kubectl, path)
	if err != nil {
		t.Fatal(err)
	}
	if client.Major() != 1 || client.Minor() != 37 || client.Patch() != 2 {
		t.Fatalf("client version = %s, want v1.37.2", client)
	}

	server, err := kubernetesVersion(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if server.Major() != 1 || server.Minor() != 38 || server.Patch() != 1 {
		t.Fatalf("server version = %s, want v1.38.1", server)
	}
}

func TestVersionChecks_KubectlVersionInfoContainsInvalidField_ReturnDecodeError(t *testing.T) {
	requireShell(t)
	script := `#!/bin/sh
printf '%s' "$TEST_VERSION_RESPONSE"
`
	path := writeExecutable(t, t.TempDir(), "kubectl", script)
	t.Setenv("TEST_VERSION_RESPONSE", `{"clientVersion":{"major":1,"gitVersion":"v1.37.2"},"serverVersion":{"major":1,"gitVersion":"v1.38.1"}}`)

	if _, err := toolVersion(context.Background(), toolname.Kubectl, path); err == nil || !strings.Contains(err.Error(), "Could not parse kubectl client version response") {
		t.Fatalf("client error = %v, want decode error", err)
	}
	if _, err := kubernetesVersion(context.Background(), path); err == nil || !strings.Contains(err.Error(), "Could not decode Kubernetes server version response") {
		t.Fatalf("server error = %v, want decode error", err)
	}
}

func TestResolve_CompatibleToolIsOnPath_UseInstalledTool(t *testing.T) {
	requireShell(t)
	dir := t.TempDir()
	path := writeExecutable(t, dir, "flux", "#!/bin/sh\nprintf 'flux version 2.10.2\\n'\n")
	t.Setenv("PATH", dir)
	count := useDownloadStub(t, nil, false)
	r := resolver{cacheDir: t.TempDir(), goos: "linux", goarch: "amd64"}
	got, _, err := r.resolve(context.Background(), toolRequirement{
		tool:            toolname.Flux,
		minimumVersion:  versionMinFlux,
		downloadVersion: versionMinFlux,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != path || *count != 0 {
		t.Fatalf("path = %q, downloads = %d; want %q and no downloads", got, *count, path)
	}
}

func TestResolve_ToolOnPathIsOutdated_DownloadAndReuseCachedTool(t *testing.T) {
	requireShell(t)
	dir := t.TempDir()
	writeExecutable(t, dir, "kubectl", "#!/bin/sh\nprintf '{\"clientVersion\":{\"gitVersion\":\"v1.35.0\"}}'\n")
	t.Setenv("PATH", dir)
	data := []byte("#!/bin/sh\nprintf '{\"clientVersion\":{\"gitVersion\":\"v1.37.0\"}}'\n")
	count := useDownloadStub(t, data, false)
	r := resolver{cacheDir: t.TempDir(), goos: "linux", goarch: "amd64"}
	requirement := toolRequirement{
		tool:            toolname.Kubectl,
		minimumVersion:  versionMinKubectl,
		downloadVersion: versionDefaultKubectl,
	}
	first, _, err := r.resolve(context.Background(), requirement)
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := r.resolve(context.Background(), requirement)
	if err != nil {
		t.Fatal(err)
	}
	if first != second || *count != 2 {
		t.Fatalf("paths = %q, %q; requests = %d; want same cached path and two requests", first, second, *count)
	}
}

func TestDownload_ChecksumDoesNotMatch_RejectExecutable(t *testing.T) {
	count := useDownloadStub(t, []byte("not a binary"), true)
	r := resolver{cacheDir: t.TempDir(), goos: "linux", goarch: "amd64"}
	path := filepath.Join(r.cacheDir, "kubectl")
	if err := r.download(context.Background(), toolname.Kubectl, versionDefaultKubectl, path); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("download error = %v, want checksum mismatch", err)
	}
	if *count != 2 {
		t.Fatalf("requests = %d, want 2", *count)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("downloaded file exists or cannot be inspected: %v", err)
	}
}

func TestDownload_ExecutableVersionDoesNotMatch_LeaveCacheUnchanged(t *testing.T) {
	requireShell(t)
	data := []byte("#!/bin/sh\nprintf '{\"clientVersion\":{\"gitVersion\":\"v1.36.1\"}}'\n")
	useDownloadStub(t, data, false)
	r := resolver{cacheDir: t.TempDir(), goos: "linux", goarch: "amd64"}
	path := filepath.Join(r.cacheDir, "kubectl")
	if err := r.download(context.Background(), toolname.Kubectl, versionDefaultKubectl, path); err == nil || !strings.Contains(err.Error(), "expected v1.37.0") {
		t.Fatalf("download error = %v, want version mismatch", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("downloaded file exists or cannot be inspected: %v", err)
	}
}

func TestResolve_FluxIsMissing_DownloadAndCacheFlux(t *testing.T) {
	requireShell(t)
	t.Setenv("PATH", t.TempDir())
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tw := tar.NewWriter(gz)
	script := []byte("#!/bin/sh\nprintf 'flux version 2.10.2\\n'\n")
	if err := tw.WriteHeader(&tar.Header{Name: "flux", Mode: 0755, Size: int64(len(script))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(script); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	count := useDownloadStub(t, archive.Bytes(), false)
	r := resolver{cacheDir: t.TempDir(), goos: "linux", goarch: "amd64"}
	path, _, err := r.resolve(context.Background(), toolRequirement{
		tool:            toolname.Flux,
		minimumVersion:  versionMinFlux,
		downloadVersion: versionMinFlux,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil || *count != 2 {
		t.Fatalf("cached flux: %v, requests = %d", err, *count)
	}
}

func TestPrepare_ClientVersionSkewIsTooLarge_DownloadMatchingKubectl(t *testing.T) {
	requireShell(t)
	dir := t.TempDir()
	old := "#!/bin/sh\nif [ \"$2\" = --client ]; then printf '{\"clientVersion\":{\"gitVersion\":\"v1.36.1\"}}'; else printf '{\"serverVersion\":{\"gitVersion\":\"v1.38.0\"}}'; fi\n"
	writeExecutable(t, dir, "kubectl", old)
	t.Setenv("PATH", dir)
	t.Setenv("HOME", t.TempDir())
	data := []byte("#!/bin/sh\nprintf '{\"clientVersion\":{\"gitVersion\":\"v1.38.0\"}}'\n")
	count := useDownloadStub(t, data, false)
	tools, err := Prepare(context.Background(), false, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tools.Kubectl, filepath.Join("kubectl", "v1.38.0")) || *count != 2 {
		t.Fatalf("kubectl = %q, requests = %d; want matching cached client", tools.Kubectl, *count)
	}
}

func TestKubernetesVersion_ServerIsTooOld_ReturnError(t *testing.T) {
	requireShell(t)
	path := writeExecutable(t, t.TempDir(), "kubectl", "#!/bin/sh\nprintf '{\"serverVersion\":{\"gitVersion\":\"v1.36.9\"}}'\n")
	if _, err := kubernetesVersion(context.Background(), path); err == nil || !strings.Contains(err.Error(), versionMinKubernetes) {
		t.Fatalf("error = %v, want minimum Kubernetes version", err)
	}
}

func TestDownload_OfficialReleasesAreRequested_InstallRunnableExecutables(t *testing.T) {
	if os.Getenv("NGUILAND_TEST_DOWNLOADS") != "1" {
		t.Skip("set NGUILAND_TEST_DOWNLOADS=1 to test official downloads")
	}
	r := resolver{cacheDir: t.TempDir(), goos: runtime.GOOS, goarch: runtime.GOARCH}
	for _, tt := range []struct {
		name    string
		version string
	}{
		{toolname.Kubectl, versionDefaultKubectl},
		{toolname.Flux, versionMinFlux},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := r.cachedOrDownload(context.Background(), toolRequirement{
				tool:            tt.name,
				minimumVersion:  tt.version,
				downloadVersion: tt.version,
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

var _ http.RoundTripper = roundTripFunc(nil)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func useDownloadStub(t *testing.T, data []byte, corrupt bool) *int {
	t.Helper()
	old := downloadClient
	t.Cleanup(func() { downloadClient = old })
	count := 0
	downloadClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		count++
		body := string(data)
		if strings.HasSuffix(req.URL.Path, ".sha256") || strings.HasSuffix(req.URL.Path, "_checksums.txt") {
			hash := sha256.Sum256(data)
			body = fmt.Sprintf("%x", hash)
			if corrupt {
				body = strings.Repeat("0", 64)
			}
			if strings.HasSuffix(req.URL.Path, "_checksums.txt") {
				body += "  " + strings.TrimSuffix(filepath.Base(req.URL.Path), "_checksums.txt") + "_linux_amd64.tar.gz\n"
			}
		}
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}
	return &count
}

func writeExecutable(t *testing.T, dir, name, script string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	return path
}

func requireShell(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("test tools use shell scripts")
	}
}
