package dockerdesktop

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/nguiland/cluster-toolkit/internal/execx"
)

func TestEnsureCoreDNSForward_ForwardRuleIsMissing_RequestFluxReconciliation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test kubectl uses a shell script")
	}
	dir := t.TempDir()
	t.Setenv("DNS_TEST_DIR", dir)
	script := `#!/bin/sh
case "$1" in
  create) printf '%s\n' 'apiVersion: v1' ;;
  apply) cat >/dev/null ;;
  annotate)
    case "$*" in
      *'reconcile.fluxcd.io/requestedAt='*) : > "$DNS_TEST_DIR/requested" ;;
      *) echo "wrong annotation: $*" >&2; exit 1 ;;
    esac ;;
  get) printf '%s\n' 'forward . 192.0.2.1 {' ;;
  rollout) ;;
  *) echo "unexpected request: $*" >&2; exit 1 ;;
esac
`
	path := filepath.Join(dir, "kubectl")
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	d := DockerDesktop{Runner: execx.Runner{Kubectl: path}}
	if err := d.ensureCoreDNSForward(context.Background(), "", "192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "requested")); err != nil {
		t.Fatalf("Flux reconciliation was not requested: %v", err)
	}
}
