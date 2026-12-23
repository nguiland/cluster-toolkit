package dependencies

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func TestWaitDependency_ResourceUsesExistenceOrReadiness_ReportActualCondition(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test kubectl uses a shell script")
	}
	path := filepath.Join(t.TempDir(), "kubectl")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf '%s\\n' \"$DEPENDENCY_WAIT_RAW\"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	coordinator := Coordinator{Runner: execx.Runner{Kubectl: path}}
	for _, tt := range []struct {
		name        string
		kind        resource.Kind
		raw         string
		description string
	}{
		{"secret", resource.KindSecret, "secret/example", "to exist"},
		{"configmap", resource.KindConfigMap, "configmap/example", "to exist"},
		{"OCI HelmRepository", resource.KindHelmRepository, `{"metadata":{"uid":"id","generation":1},"spec":{"type":"oci"}}`, "to exist"},
		{"HTTP HelmRepository", resource.KindHelmRepository, `{"metadata":{"uid":"id","generation":1},"spec":{"type":"default"},"status":{"observedGeneration":1,"conditions":[{"type":"Ready","status":"True"}]}}`, "to be ready"},
		{"HelmRelease", resource.KindHelmRelease, `{"metadata":{"uid":"id","generation":1},"status":{"observedGeneration":1,"conditions":[{"type":"Ready","status":"True","lastTransitionTime":"2026-01-02T03:04:05Z","observedGeneration":1}]}}`, "to be ready"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("DEPENDENCY_WAIT_RAW", tt.raw)
			ref := resource.NewReference("platform", "example", tt.kind)
			var expected snapshot
			if tt.kind != resource.KindSecret && tt.kind != resource.KindConfigMap {
				var err error
				expected, err = readSnapshot(ref, []byte(tt.raw))
				if err != nil {
					t.Fatal(err)
				}
			}
			var logs strings.Builder
			logx.SetOutputSink(func(data []byte) { _, _ = logs.Write(data) })
			t.Cleanup(func() { logx.SetOutputSink(nil) })
			if err := coordinator.wait(context.Background(), ref, "1s", expected); err != nil {
				t.Fatal(err)
			}
			want := "Waiting for " + tt.kind.Lower() + "/example " + tt.description + " in namespace platform"
			if !strings.Contains(logs.String(), want) {
				t.Errorf("log = %q, want %q", logs.String(), want)
			}
		})
	}
}

func TestWait_ReleaseInitiallyDoesNotExist_UseBootstrapAndRetry(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test kubectl uses a shell script")
	}
	var logs strings.Builder
	logx.SetOutputSink(func(data []byte) { _, _ = logs.Write(data) })
	t.Cleanup(func() { logx.SetOutputSink(nil) })
	dir := t.TempDir()
	t.Setenv("DEPENDENCY_TEST_DIR", dir)
	script := `#!/bin/sh
case "$2/$3" in
  helmrelease/forgejo)
    if [ ! -f "$DEPENDENCY_TEST_DIR/available" ]; then
      if [ -f "$DEPENDENCY_TEST_DIR/third-seen" ]; then
        : > "$DEPENDENCY_TEST_DIR/available"
      elif [ -f "$DEPENDENCY_TEST_DIR/second-seen" ]; then
        : > "$DEPENDENCY_TEST_DIR/third-seen"
      elif [ -f "$DEPENDENCY_TEST_DIR/seen" ]; then
        : > "$DEPENDENCY_TEST_DIR/second-seen"
      else
        : > "$DEPENDENCY_TEST_DIR/seen"
      fi
      exit 0
    fi
    printf '%s\n' '{"metadata":{"uid":"release","generation":1,"labels":{"kustomize.toolkit.fluxcd.io/name":"forgejo-releases","kustomize.toolkit.fluxcd.io/namespace":"local"}},"spec":{"chartRef":{"kind":"OCIRepository","name":"chart"}},"status":{"observedGeneration":1,"conditions":[{"type":"Ready","status":"True"}]}}'
    ;;
  kustomization/forgejo-releases)
    ready=True
    if [ ! -f "$DEPENDENCY_TEST_DIR/owner-first" ]; then
      : > "$DEPENDENCY_TEST_DIR/owner-first"
    elif [ ! -f "$DEPENDENCY_TEST_DIR/owner-second" ]; then
      : > "$DEPENDENCY_TEST_DIR/owner-second"
      ready=False
    elif [ ! -f "$DEPENDENCY_TEST_DIR/owner-third" ]; then
      : > "$DEPENDENCY_TEST_DIR/owner-third"
    elif [ ! -f "$DEPENDENCY_TEST_DIR/owner-reconciling" ]; then
      : > "$DEPENDENCY_TEST_DIR/owner-reconciling"
      ready=False
    else
      : > "$DEPENDENCY_TEST_DIR/owner-recovered"
    fi
    reason=ReconciliationSucceeded
    message="Reconciliation completed"
    if [ "$ready" = False ]; then
      reason=DependencyNotReady
      message="Waiting for upstream"
    fi
    printf '%s\n' '{"metadata":{"uid":"owner","generation":1},"spec":{"sourceRef":{"kind":"GitRepository","name":"source"}},"status":{"observedGeneration":1,"conditions":[{"type":"Ready","status":"'"$ready"'","reason":"'"$reason"'","message":"'"$message"'"}]}}'
    ;;
  gitrepository/source|ocirepository/chart)
    printf '%s\n' '{"metadata":{"uid":"source","generation":1},"status":{"observedGeneration":1,"conditions":[{"type":"Ready","status":"True"}]}}'
    ;;
  *) echo "unexpected kubectl request: $*" >&2; exit 1 ;;
esac
`
	path := filepath.Join(dir, "kubectl")
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	coordinator := New(execx.Runner{Kubectl: path})
	release := resource.NewReference("platform", "forgejo", resource.KindHelmRelease)
	bootstrap := resource.NewReference("local", "forgejo-releases", resource.KindKustomization)
	if err := coordinator.Wait(context.Background(), release, bootstrap, "10s"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logs.String(), "Missing resources while discovering dependencies for helmrelease/forgejo in namespace platform: "+release.String()) ||
		!strings.Contains(logs.String(), "No currently discovered resources are missing for helmrelease/forgejo in namespace platform") {
		t.Errorf("missing discovery progress in logs: %s", logs.String())
	}
	if !strings.Contains(logs.String(), "Discovery context local/kustomization/forgejo-releases | Ready=True (ReconciliationSucceeded): Reconciliation completed") {
		t.Errorf("missing Kustomization condition in discovery progress: %s", logs.String())
	}
	if !strings.Contains(logs.String(), "Discovery context local/kustomization/forgejo-releases | Ready=False (DependencyNotReady): Waiting for upstream") {
		t.Errorf("missing updated Kustomization condition in discovery progress: %s", logs.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "available")); err != nil {
		t.Fatalf("release was not retried: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "owner-recovered")); err != nil {
		t.Fatalf("reconciling owner was not retried: %v", err)
	}
}
