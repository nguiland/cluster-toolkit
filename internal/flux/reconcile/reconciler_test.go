package reconcile

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func TestReconcileAndWait_ResourceIsAlreadyReady_WaitForRequestAndCurrentGeneration(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test kubectl uses a shell script")
	}
	for _, kind := range []resource.Kind{
		resource.KindKustomization, resource.KindHelmRelease,
		resource.KindGitRepository, resource.KindHelmChart,
	} {
		t.Run(string(kind), func(t *testing.T) {
			testReconcileAndWait(t, kind)
		})
	}
}

func testReconcileAndWait(t *testing.T, kind resource.Kind) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("RECONCILE_TEST_DIR", dir)
	script := `#!/bin/sh
case "$1" in
  annotate)
    case "$6" in
      reconcile.fluxcd.io/requestedAt=*) printf '%s' "${6#*=}" > "$RECONCILE_TEST_DIR/request" ;;
      *) echo "wrong annotation: $*" >&2; exit 1 ;;
    esac ;;
  get)
    stamp=$(cat "$RECONCILE_TEST_DIR/request")
    if [ ! -f "$RECONCILE_TEST_DIR/first" ]; then
      : > "$RECONCILE_TEST_DIR/first"
      handled=old
      observed=2
    elif [ ! -f "$RECONCILE_TEST_DIR/second" ]; then
      : > "$RECONCILE_TEST_DIR/second"
      handled="$stamp"
      observed=1
    elif [ ! -f "$RECONCILE_TEST_DIR/third" ]; then
      : > "$RECONCILE_TEST_DIR/third"
      handled="$stamp"
      observed=2
      ready=False
    else
      : > "$RECONCILE_TEST_DIR/fourth"
      handled="$stamp"
      observed=2
    fi
    printf '{"metadata":{"generation":2,"annotations":{"reconcile.fluxcd.io/requestedAt":"%s"}},"status":{"lastHandledReconcileAt":"%s","observedGeneration":%s,"conditions":[{"type":"Ready","status":"%s"}]}}\n' "$stamp" "$handled" "$observed" "${ready:-True}" ;;
  *) echo "unexpected request: $*" >&2; exit 1 ;;
esac
`
	path := filepath.Join(dir, "kubectl")
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	client := Reconciler{Runner: execx.Runner{Kubectl: path}, Poll: 10 * time.Millisecond}
	ref := resource.NewReference("local", "example", kind)
	if err := client.ReconcileAndWait(context.Background(), ref, "2s"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "fourth")); err != nil {
		t.Fatalf("returned before request, generation and readiness were observed: %v", err)
	}
}

func TestWait_RequestIsReplacedOrFails_ReturnError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test kubectl uses a shell script")
	}
	path := filepath.Join(t.TempDir(), "kubectl")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf '%s\\n' \"$RECONCILE_TEST_RAW\"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	client := Reconciler{Runner: execx.Runner{Kubectl: path}, Poll: 10 * time.Millisecond}
	ref := resource.NewReference("local", "common", resource.KindKustomization)
	for _, tt := range []struct {
		name string
		raw  string
		want string
	}{
		{"replaced", `{"metadata":{"annotations":{"reconcile.fluxcd.io/requestedAt":"other"}}}`, "changed or was removed; retry reconciliation"},
		{"removed", `{"metadata":{"annotations":{}}}`, "changed or was removed; retry reconciliation"},
		{"terminal failure", `{"metadata":{"annotations":{"reconcile.fluxcd.io/requestedAt":"request"}},"status":{"lastHandledReconcileAt":"request","conditions":[{"type":"Ready","status":"False","reason":"ArtifactFailed"}]}}`, "ArtifactFailed"},
		{"invalid timestamp", `{"metadata":{"annotations":{"reconcile.fluxcd.io/requestedAt":"request"}},"status":{"lastHandledReconcileAt":"request","conditions":[{"type":"Ready","status":"True","lastTransitionTime":"invalid"}]}}`, "Unable to parse reconciliation status"},
		{"invalid status", `{`, "Unable to parse reconciliation status"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("RECONCILE_TEST_RAW", tt.raw)
			err := client.wait(context.Background(), ref, "request", "1s")
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
		})
	}
}
