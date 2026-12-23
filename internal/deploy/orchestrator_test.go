package deploy

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nguiland/cluster-toolkit/internal/config"
	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/flux"
	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func TestDeploy_RequiredValuesAreEmptyOrWhitespace_ReturnErrorBeforePreparingEnvironment(t *testing.T) {
	tests := []struct {
		name        string
		environment string
		namespace   string
		bootstrap   string
		want        string
	}{
		{"empty environment", "", "local", "platform", "An environment is required"},
		{"whitespace environment", " \t", "local", "platform", "An environment is required"},
		{"empty namespace", "local", "", "platform", "A namespace is required"},
		{"whitespace namespace", "local", " \t", "platform", "A namespace is required"},
		{"empty bootstrap namespace", "local", "local", "", "A bootstrap namespace is required"},
		{"whitespace bootstrap namespace", "local", "local", " \t", "A bootstrap namespace is required"},
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			orchestrator := Orchestrator{cfg: config.Config{BootstrapNamespace: tt.bootstrap}}
			err := orchestrator.Deploy(ctx, tt.environment, tt.namespace)
			if err == nil || err.Error() != tt.want {
				t.Fatalf("Deploy() error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestDeploy_NamespaceHasSurroundingWhitespace_TrimBeforeUse(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test kubectl uses a shell script")
	}
	dir := t.TempDir()
	t.Setenv("DEPLOY_TRIM_TEST_DIR", dir)
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$DEPLOY_TRIM_TEST_DIR/args"
case "$1/$2/$3" in
  get/kustomization/namespace)
    printf '%s\n' '{"status":{"conditions":[{"type":"Ready","status":"True"}]}}' ;;
  get/kustomization/common)
    case "$*" in
      *"-o json"*)
        stamp=$(cat "$DEPLOY_TRIM_TEST_DIR/stamp")
        printf '{"metadata":{"generation":1,"annotations":{"reconcile.fluxcd.io/requestedAt":"%s"}},"status":{"observedGeneration":1,"lastHandledReconcileAt":"%s","conditions":[{"type":"Ready","status":"True"}]}}\n' "$stamp" "$stamp" ;;
      *) printf '%s\n' 'kustomization/common' ;;
    esac ;;
  annotate/kustomization/common)
    printf '%s' "${6#*=}" > "$DEPLOY_TRIM_TEST_DIR/stamp" ;;
  get/helmrelease/-n)
    if [ "$4" = local ]; then
      printf '%s\n' '{"items":[]}'
    else
      echo "stop after namespace checks" >&2
      exit 1
    fi ;;
  get/secret/forgejo-docker-config) exit 1 ;;
  *) echo "unexpected request $*" >&2; exit 1 ;;
esac
`
	path := filepath.Join(dir, "kubectl")
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	orchestrator := New(config.Config{BootstrapNamespace: "platform"}, execx.Runner{Kubectl: path})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := orchestrator.Deploy(ctx, " int ", " local\n")
	if err == nil || !strings.Contains(err.Error(), "Unable to list HelmReleases in platform") {
		t.Fatalf("Deploy() error = %v, want the test query error for platform", err)
	}
	args, err := os.ReadFile(filepath.Join(dir, "args"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"get kustomization common -n local",
		"get helmrelease -n platform -o json",
	} {
		if !strings.Contains(string(args), want+"\n") {
			t.Errorf("kubectl requests = %q, want %q", args, want)
		}
	}
}

func TestPrepareEnvironment_LocalProviderIsUnsupported_ReturnErrorBeforeWaitingForNamespace(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	orchestrator := Orchestrator{cfg: config.Config{LocalClusterProvider: "kind"}}
	err := orchestrator.prepareEnvironment(ctx, "local", "local")
	if err == nil || !strings.Contains(err.Error(), "Unsupported local cluster provider") {
		t.Fatalf("prepareEnvironment() error = %v, want unsupported provider error", err)
	}
}

func TestConfigureProvider_LocalProviderIsUnsupported_ReturnError(t *testing.T) {
	tests := []string{"kind", "docker_desktop"}

	for _, provider := range tests {
		t.Run(provider, func(t *testing.T) {
			orchestrator := Orchestrator{
				cfg: config.Config{
					LocalClusterProvider: provider,
				},
			}

			if err := orchestrator.configureProvider(context.Background(), "local"); err == nil {
				t.Fatal("configureProvider() returned nil, want error")
			}
		})
	}
}

func TestConfigureProvider_EnvironmentIsNonLocal_DoNotReturnError(t *testing.T) {
	orchestrator := Orchestrator{
		cfg: config.Config{
			LocalClusterProvider: "kind",
		},
	}

	if err := orchestrator.configureProvider(context.Background(), "prod"); err != nil {
		t.Fatalf("configureProvider() returned error %v, want nil", err)
	}
}

func TestConfigureRegistryAuth_LocalProviderIsUnsupported_ReturnError(t *testing.T) {
	tests := []string{"kind", "docker_desktop"}

	for _, provider := range tests {
		t.Run(provider, func(t *testing.T) {
			orchestrator := Orchestrator{
				cfg: config.Config{
					LocalClusterProvider: provider,
				},
			}

			if err := orchestrator.configureRegistryAuth(context.Background(), "local"); err == nil {
				t.Fatal("configureRegistryAuth() returned nil, want error")
			}
		})
	}
}

func TestConfigureRegistryAuth_EnvironmentIsNonLocal_DoNotReturnError(t *testing.T) {
	orchestrator := Orchestrator{
		cfg: config.Config{
			LocalClusterProvider: "kind",
		},
	}

	if err := orchestrator.configureRegistryAuth(context.Background(), "prod"); err != nil {
		t.Fatalf("configureRegistryAuth() returned error %v, want nil", err)
	}
}

func TestSuspendDependents_SuspensionFails_RestoreOnlyChangedReleasesDuringCleanup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test kubectl uses a shell script")
	}
	dir := t.TempDir()
	t.Setenv("DEPLOY_SUSPENSION_TEST_DIR", dir)
	script := `#!/bin/sh
case "$1/$2/$3" in
  get/helmrelease/-n)
    if [ "$4" = local ]; then
      printf '%s\n' '{"items":[]}'
    else
      printf '%s\n' '{"items":[{"metadata":{"name":"a","namespace":"platform"},"spec":{"dependsOn":[{"name":"forgejo"}]}},{"metadata":{"name":"b","namespace":"platform"},"spec":{"dependsOn":[{"name":"forgejo"}]}},{"metadata":{"name":"c","namespace":"platform"},"spec":{"dependsOn":[{"name":"forgejo"}]}}]}'
    fi ;;
  get/helmrelease/a)
    printf '%s\n' '{"metadata":{"uid":"a","resourceVersion":"1"},"spec":{"suspend":false}}' ;;
  get/helmrelease/b)
    value=false
    if [ -f "$DEPLOY_SUSPENSION_TEST_DIR/b-suspended" ]; then value=true; fi
    printf '{"metadata":{"uid":"b","resourceVersion":"1"},"spec":{"suspend":%s}}\n' "$value" ;;
  get/helmrelease/c)
    printf '%s\n' '{"metadata":{"uid":"c","resourceVersion":"1"},"spec":{"suspend":true}}' ;;
  patch/helmrelease/a)
    echo "intentional failure" >&2
    exit 1 ;;
  patch/helmrelease/b)
    case "$*" in
      *'"path":"/spec/suspend","value":true'*)
        : > "$DEPLOY_SUSPENSION_TEST_DIR/b-suspended" ;;
      *'"path":"/spec/suspend","value":false'*)
        if [ -f "$DEPLOY_SUSPENSION_TEST_DIR/fail-resume" ]; then
          echo "restore failed" >&2
          exit 1
        fi
        rm "$DEPLOY_SUSPENSION_TEST_DIR/b-suspended" ;;
    esac ;;
  patch/helmrelease/c)
    : > "$DEPLOY_SUSPENSION_TEST_DIR/c-patched"
    exit 1 ;;
  annotate/helmrelease/b) ;;
  get/secret/*) exit 1 ;;
  *) echo "unexpected request $*" >&2; exit 1 ;;
esac
`
	path := filepath.Join(dir, "kubectl")
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	runner := execx.Runner{Kubectl: path}
	orchestrator := Orchestrator{Flux: flux.New(runner)}
	orchestrator.Forgejo.Runner = runner
	state := deploymentState{namespace: "local", bootstrapNamespace: "platform"}
	target := resource.NewReference("platform", infra.HelmReleaseForgejo, resource.KindHelmRelease)
	var err error
	state.dependentSuspension, err = orchestrator.Flux.SuspendDependents(context.Background(), target, state.namespace, state.bootstrapNamespace)
	if err == nil {
		t.Fatal("expected suspension failure")
	}
	if _, err := os.Stat(filepath.Join(dir, "b-suspended")); err != nil {
		t.Fatalf("b was not suspended before failure: %v", err)
	}
	fail := filepath.Join(dir, "fail-resume")
	if err := os.WriteFile(fail, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := orchestrator.cleanupDeployment(&state); err == nil || !strings.Contains(err.Error(), "suspension") {
		t.Fatalf("cleanup error = %v, want restoration error", err)
	}
	if err := os.Remove(fail); err != nil {
		t.Fatal(err)
	}
	if err := orchestrator.cleanupDeployment(&state); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "b-suspended")); !os.IsNotExist(err) {
		t.Fatalf("b was not restored: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "c-patched")); !os.IsNotExist(err) {
		t.Fatalf("previously suspended c was patched: %v", err)
	}
}

func TestSuspendDependents_TargetIsNotForgejo_SuspendItsDependents(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test kubectl uses a shell script")
	}
	dir := t.TempDir()
	t.Setenv("DEPLOY_SUSPENSION_TEST_DIR", dir)
	script := `#!/bin/sh
case "$1/$2/$3" in
  get/helmrelease/-n)
    if [ "$4" = local ]; then
      printf '%s\n' '{"items":[]}'
    else
      printf '%s\n' '{"items":[{"metadata":{"name":"worker","namespace":"platform"},"spec":{"dependsOn":[{"name":"warehouse"}]}}]}'
    fi ;;
  get/helmrelease/worker)
    printf '%s\n' '{"metadata":{"uid":"worker-uid","resourceVersion":"1"},"spec":{"suspend":false}}' ;;
  patch/helmrelease/worker)
    case "$*" in
      *'"path":"/spec/suspend","value":true'*)
        : > "$DEPLOY_SUSPENSION_TEST_DIR/worker-suspended" ;;
      *) echo "unexpected patch $*" >&2; exit 1 ;;
    esac ;;
  *) echo "unexpected request $*" >&2; exit 1 ;;
esac
`
	path := filepath.Join(dir, "kubectl")
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	orchestrator := Orchestrator{Flux: flux.New(execx.Runner{Kubectl: path})}
	state := deploymentState{namespace: "local", bootstrapNamespace: "platform"}
	target := resource.NewReference("platform", "warehouse", resource.KindHelmRelease)
	var err error
	state.dependentSuspension, err = orchestrator.Flux.SuspendDependents(context.Background(), target, state.namespace, state.bootstrapNamespace)
	if err != nil {
		t.Fatal(err)
	}
	worker := resource.NewReference("platform", "worker", resource.KindHelmRelease)
	ordered := state.dependentSuspension.Plan.Ordered()
	if len(ordered) != 1 || ordered[0] != worker {
		t.Fatalf("dependents = %v, want worker", ordered)
	}
	if _, err := os.Stat(filepath.Join(dir, "worker-suspended")); err != nil {
		t.Fatalf("worker was not suspended: %v", err)
	}
}

func TestSuspendDependents_TargetIsKustomization_SuspendAndRestoreItsDependents(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test kubectl uses a shell script")
	}
	dir := t.TempDir()
	t.Setenv("DEPLOY_SUSPENSION_TEST_DIR", dir)
	script := `#!/bin/sh
case "$1/$2/$3" in
  get/kustomization/-n)
    if [ "$4" = local ]; then
      printf '%s\n' '{"items":[]}'
    else
      printf '%s\n' '{"items":[{"metadata":{"name":"a","namespace":"platform"},"spec":{"dependsOn":[{"name":"root"}]}},{"metadata":{"name":"b","namespace":"platform"},"spec":{"dependsOn":[{"name":"a"}]}},{"metadata":{"name":"c","namespace":"platform"},"spec":{"dependsOn":[{"name":"root"}]}}]}'
    fi ;;
  get/kustomization/a|get/kustomization/b|get/kustomization/c)
    value=false
    if [ "$3" = c ] || [ -f "$DEPLOY_SUSPENSION_TEST_DIR/$3-suspended" ]; then value=true; fi
    printf '{"metadata":{"uid":"%s-uid","resourceVersion":"1"},"spec":{"suspend":%s}}\n' "$3" "$value" ;;
  patch/kustomization/a|patch/kustomization/b)
    case "$*" in
      *'"path":"/spec/suspend","value":true'*)
        : > "$DEPLOY_SUSPENSION_TEST_DIR/$3-suspended"
        printf 'suspend %s\n' "$3" >> "$DEPLOY_SUSPENSION_TEST_DIR/changes" ;;
      *'"path":"/spec/suspend","value":false'*)
        rm "$DEPLOY_SUSPENSION_TEST_DIR/$3-suspended"
        printf 'resume %s\n' "$3" >> "$DEPLOY_SUSPENSION_TEST_DIR/changes" ;;
      *) echo "unexpected patch $*" >&2; exit 1 ;;
    esac ;;
  annotate/kustomization/a|annotate/kustomization/b)
    case "$*" in
      *'reconcile.fluxcd.io/requestedAt='*) ;;
      *) echo "missing reconciliation annotation: $*" >&2; exit 1 ;;
    esac ;;
  get/secret/*) exit 1 ;;
  *) echo "unexpected request $*" >&2; exit 1 ;;
esac
`
	path := filepath.Join(dir, "kubectl")
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	runner := execx.Runner{Kubectl: path}
	orchestrator := Orchestrator{Flux: flux.New(runner)}
	orchestrator.Forgejo.Runner = runner
	state := deploymentState{namespace: "local", bootstrapNamespace: "platform"}
	target := resource.NewReference("platform", "root", resource.KindKustomization)
	var err error
	state.dependentSuspension, err = orchestrator.Flux.SuspendDependents(context.Background(), target, state.namespace, state.bootstrapNamespace)
	if err != nil {
		t.Fatal(err)
	}
	c := resource.NewReference("platform", "c", resource.KindKustomization)
	if !state.dependentSuspension.PreviouslySuspended(c) {
		t.Fatal("previously suspended kustomization was not recorded")
	}
	a := resource.NewReference("platform", "a", resource.KindKustomization)
	if err := orchestrator.Flux.ResumeDependents(context.Background(), &state.dependentSuspension, state.dependentSuspension.Plan.Through(a)); err != nil {
		t.Fatal(err)
	}
	if err := orchestrator.cleanupDeployment(&state); err != nil {
		t.Fatal(err)
	}
	changes, err := os.ReadFile(filepath.Join(dir, "changes"))
	if err != nil || string(changes) != "suspend b\nsuspend a\nresume a\nresume b\n" {
		t.Fatalf("changes = %q, error = %v", changes, err)
	}
}
