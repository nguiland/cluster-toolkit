package deploy

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/flux"
	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/pipeline"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func TestRunPipelineBatch_EntriesAreInvalid_ReturnError(t *testing.T) {
	tests := []struct {
		name    string
		entries []pipelineBatchEntry
		want    string
	}{
		{"empty", nil, "Pipeline batch must contain at least one pipeline"},
		{"missing repository", []pipelineBatchEntry{{manifest: "one.yaml"}}, "entry 1 requires"},
		{"missing manifest", []pipelineBatchEntry{{repository: "one", manifest: " "}}, "entry 1 requires"},
		{"later entry", []pipelineBatchEntry{{repository: "one", manifest: "one.yaml"}, {}}, "entry 2 requires"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := (Orchestrator{}).runPipelineBatch(context.Background(), pipelineBatch{entries: tt.entries})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestRunPipelineBatch_ThreePipelinesAreProvided_PrepareRepositoriesAndRunPipelines(t *testing.T) {
	orchestrator, dir := newBatchTestOrchestrator(t, "one two three")
	entries := []pipelineBatchEntry{
		{repository: "one", manifest: "one.yaml", label: "first"},
		{repository: "two", manifest: "two.yaml", label: "second"},
		{repository: "three", manifest: "three.yaml", label: "third"},
	}
	for _, entry := range entries {
		content := entry.repository + "\n${ENVIRONMENT}/${BOOTSTRAP_NAMESPACE}/${BOOTSTRAP_ORGANIZATION}\n"
		if err := os.WriteFile(filepath.Join(dir, entry.manifest), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := orchestrator.runPipelineBatch(ctx, pipelineBatch{
		namespace:          "local",
		bootstrapNamespace: "platform",
		organization:       "org",
		entries:            entries,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(dir, "created-"+entry.repository))
		want := entry.repository + "\nlocal/platform/org\n"
		if err != nil || string(data) != want {
			t.Errorf("%s: manifest = %q, error = %v; want %q", entry.repository, data, err, want)
		}
	}
}

func TestRunPipelineBatch_ManifestIsMissing_ReturnErrorWithLabel(t *testing.T) {
	orchestrator, _ := newBatchTestOrchestrator(t, "one")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := orchestrator.runPipelineBatch(ctx, pipelineBatch{
		bootstrapNamespace: "platform",
		entries: []pipelineBatchEntry{
			{repository: "one", manifest: "missing.yaml", label: "custom pipeline"},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "custom pipeline:") ||
		!strings.Contains(err.Error(), "missing.yaml") {
		t.Fatalf("error = %v, want pipeline label and missing manifest", err)
	}
}

func TestRunPipelineBatch_RepositoryPreparationFails_ReturnErrorWithoutStartingPipelines(t *testing.T) {
	orchestrator, dir := newBatchTestOrchestrator(t, "one two")
	t.Setenv("BATCH_TEST_FAIL_REPOSITORY", "two")
	for _, repo := range []string{"one", "two"} {
		if err := os.WriteFile(filepath.Join(dir, repo+".yaml"), []byte(repo+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := orchestrator.runPipelineBatch(ctx, pipelineBatch{
		bootstrapNamespace: "platform",
		entries: []pipelineBatchEntry{
			{repository: "one", manifest: "one.yaml"},
			{repository: "two", manifest: "two.yaml"},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "Unable to prepare PipelineRun repositories") {
		t.Fatalf("error = %v, want repository preparation error", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "create-attempted")); !os.IsNotExist(err) {
		t.Errorf("pipelines should not have started; stat error = %v", err)
	}
}

func TestPrepareForgejoDependents_SuspensionPlansVary_PublishBeforeHandoff(t *testing.T) {
	tests := []struct {
		name string
		plan string
	}{
		{"listener suspended", "parallel"},
		{"listener absent from snapshot", "missing"},
		{"provisioner absent from snapshot", "missing-provisioner"},
		{"listener required by provisioner", "prerequisite"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			orchestrator, state, dir := newWorkloadsTestOrchestrator(t, ctx, tt.plan)
			if err := orchestrator.prepareForgejoDependents(ctx, &state); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(dir, "handoff")); err != nil {
				t.Fatalf("handoff was not verified: %v", err)
			}
		})
	}
}

func TestPrepareForgejoDependents_ListenerAlreadySuspended_DoNotStartPipelines(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	orchestrator, state, dir := newWorkloadsTestOrchestrator(t, ctx, "already-suspended")
	err := orchestrator.prepareForgejoDependents(ctx, &state)
	if err == nil || !strings.Contains(err.Error(), "git event listener") {
		t.Fatalf("error = %v, want git event listener suspension error", err)
	}
	assertFileAbsent(t, filepath.Join(dir, "handoff"))
	assertFileAbsent(t, filepath.Join(dir, "create-attempted"))
}

func TestPrepareForgejoDependents_PipelineFails_DoNotResumeProvisioner(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	orchestrator, state, dir := newWorkloadsTestOrchestrator(t, ctx, "parallel")
	t.Setenv("BATCH_TEST_FAIL_PIPELINE", repositoryAppsGitEventListener)
	err := orchestrator.prepareForgejoDependents(ctx, &state)
	if err == nil || !strings.Contains(err.Error(), "task(s) failed") {
		t.Fatalf("error = %v, want pipeline failure", err)
	}
	assertFileAbsent(t, filepath.Join(dir, "handoff"))
	if _, err := os.Stat(filepath.Join(dir, "suspended-"+infra.HelmReleaseForgejoRegistryProvisioner)); err != nil {
		t.Fatalf("provisioner was resumed after pipeline failure: %v", err)
	}
}

func newWorkloadsTestOrchestrator(t *testing.T, ctx context.Context, plan string) (Orchestrator, deploymentState, string) {
	t.Helper()
	entries := []pipelineBatchEntry{
		{repository: repositoryAppsForgejoRegistryProvisioner, manifest: manifestForgejoRegistryProvisionerImage},
		{repository: repositoryChartsForgejoRegistryProvisioner, manifest: manifestForgejoRegistryProvisionerChart},
		{repository: repositoryAppsGitEventListener, manifest: manifestGitEventListenerImage},
		{repository: repositoryChartsGitEventListener, manifest: manifestGitEventListenerChart},
	}
	repositories := strings.Join([]string{
		repositoryAppsForgejoRegistryProvisioner,
		repositoryChartsForgejoRegistryProvisioner,
		repositoryAppsGitEventListener,
		repositoryChartsGitEventListener,
	}, " ")
	orchestrator, dir := newBatchTestOrchestrator(t, repositories)
	orchestrator.Runner = orchestrator.Flux.Runner
	t.Setenv("BATCH_TEST_DEPLOY_PLAN", plan)
	t.Setenv("BATCH_TEST_FAIL_PIPELINE", "")
	for _, entry := range entries {
		path := filepath.Join(dir, entry.manifest)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(entry.repository+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}

	state := deploymentState{namespace: "local", bootstrapNamespace: "platform"}
	target := resource.NewReference("platform", infra.HelmReleaseForgejo, resource.KindHelmRelease)
	var err error
	state.dependentSuspension, err = orchestrator.Flux.SuspendDependents(ctx, target, "platform")
	if err != nil {
		t.Fatal(err)
	}
	return orchestrator, state, dir
}

func assertFileAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be absent; stat error = %v", path, err)
	}
}

func newBatchTestOrchestrator(t *testing.T, repositories string) (Orchestrator, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("test kubectl uses a shell script")
	}
	dir := t.TempDir()
	t.Setenv("BATCH_TEST_DIR", dir)
	t.Setenv("BATCH_TEST_REPOSITORIES", repositories)
	script := `#!/bin/sh
case "$1/$2" in
  get/gitrepository)
    : > "$BATCH_TEST_DIR/started-$3"
    for repo in $BATCH_TEST_REPOSITORIES; do
      attempts=0
      while [ ! -f "$BATCH_TEST_DIR/started-$repo" ]; do
        attempts=$((attempts + 1))
        if [ "$attempts" -ge 100 ]; then
          echo "repositories were not prepared concurrently" >&2
          exit 1
        fi
        sleep 0.05
      done
    done
    stamp=""
    if [ -f "$BATCH_TEST_DIR/request-$3" ]; then
      stamp=$(cat "$BATCH_TEST_DIR/request-$3")
      : > "$BATCH_TEST_DIR/ready-$3"
    fi
    printf '{"metadata":{"generation":1,"annotations":{"reconcile.fluxcd.io/requestedAt":"%s"}},"status":{"observedGeneration":1,"lastHandledReconcileAt":"%s","conditions":[{"type":"Ready","status":"True"}]}}\n' "$stamp" "$stamp"
    ;;
  annotate/gitrepository)
    if [ "$3" = "$BATCH_TEST_FAIL_REPOSITORY" ]; then
      echo "repository annotation failed" >&2
      exit 1
    fi
    case "$6" in
      reconcile.fluxcd.io/requestedAt=*) printf '%s' "${6#*=}" > "$BATCH_TEST_DIR/request-$3" ;;
      *) echo "missing reconciliation annotation: $*" >&2; exit 1 ;;
    esac
    ;;
  create/-f)
    : > "$BATCH_TEST_DIR/create-attempted"
    name=$(head -n 1 "$3")
    for repo in $BATCH_TEST_REPOSITORIES; do
      if [ ! -f "$BATCH_TEST_DIR/ready-$repo" ]; then
        echo "pipeline started before repositories were ready" >&2
        exit 1
      fi
    done
    cp "$3" "$BATCH_TEST_DIR/created-$name"
    printf '%s\n' "$name"
    ;;
  get/pipelinerun)
    if [ -n "$BATCH_TEST_DEPLOY_PLAN" ]; then
      for repo in $BATCH_TEST_REPOSITORIES; do
        attempts=0
        while [ ! -f "$BATCH_TEST_DIR/created-$repo" ]; do
          attempts=$((attempts + 1))
          if [ "$attempts" -ge 100 ]; then
            echo "pipelines did not start concurrently" >&2
            exit 1
          fi
          sleep 0.05
        done
      done
    fi
    : > "$BATCH_TEST_DIR/finished-$3"
    if [ "$3" = "$BATCH_TEST_FAIL_PIPELINE" ]; then
      printf '%s\n' '{"status":{"conditions":[{"type":"Succeeded","status":"False","reason":"Failed"}]}}'
    else
      printf '%s\n' '{"status":{"conditions":[{"type":"Succeeded","status":"True"}]}}'
    fi
    ;;
  get/helmrelease)
    if [ "$3" = -n ]; then
      case "$BATCH_TEST_DEPLOY_PLAN" in
        missing)
          printf '%s\n' '{"items":[{"metadata":{"name":"forgejo-registry-provisioner","namespace":"platform"},"spec":{"dependsOn":[{"name":"forgejo"}]}}]}' ;;
        missing-provisioner)
          printf '%s\n' '{"items":[{"metadata":{"name":"git-event-listener","namespace":"platform"},"spec":{"dependsOn":[{"name":"forgejo"}]}}]}' ;;
        prerequisite)
          printf '%s\n' '{"items":[{"metadata":{"name":"forgejo-registry-provisioner","namespace":"platform"},"spec":{"dependsOn":[{"name":"git-event-listener"}]}},{"metadata":{"name":"git-event-listener","namespace":"platform"},"spec":{"dependsOn":[{"name":"forgejo"}]}}]}' ;;
        *)
          printf '%s\n' '{"items":[{"metadata":{"name":"forgejo-registry-provisioner","namespace":"platform"},"spec":{"dependsOn":[{"name":"forgejo"}]}},{"metadata":{"name":"git-event-listener","namespace":"platform"},"spec":{"dependsOn":[{"name":"forgejo"}]}}]}' ;;
      esac
    else
      suspended=false
      if [ -f "$BATCH_TEST_DIR/suspended-$3" ] || { [ "$BATCH_TEST_DEPLOY_PLAN" = already-suspended ] && [ "$3" = git-event-listener ]; }; then
        suspended=true
      fi
      stamp=""
      if [ -f "$BATCH_TEST_DIR/request-helmrelease-$3" ]; then stamp=$(cat "$BATCH_TEST_DIR/request-helmrelease-$3"); fi
      printf '{"metadata":{"uid":"%s","resourceVersion":"1","generation":1,"annotations":{"reconcile.fluxcd.io/requestedAt":"%s"}},"spec":{"suspend":%s},"status":{"observedGeneration":1,"lastHandledReconcileAt":"%s","conditions":[{"type":"Ready","status":"True"}]}}\n' "$3" "$stamp" "$suspended" "$stamp"
    fi
    ;;
  patch/helmrelease)
    case "$*" in
      *'"path":"/spec/suspend","value":true'*)
        : > "$BATCH_TEST_DIR/suspended-$3" ;;
      *'"path":"/spec/suspend","value":false'*)
        if [ "$3" = forgejo-registry-provisioner ]; then
          for repo in $BATCH_TEST_REPOSITORIES; do
            if [ ! -f "$BATCH_TEST_DIR/finished-$repo" ]; then
              echo "provisioner resumed before pipeline completion: $repo" >&2
              exit 1
            fi
          done
        elif [ "$BATCH_TEST_DEPLOY_PLAN" != prerequisite ] && [ ! -f "$BATCH_TEST_DIR/handoff" ]; then
          echo "listener resumed before handoff" >&2
          exit 1
        fi
        rm "$BATCH_TEST_DIR/suspended-$3" ;;
      *) echo "unexpected patch: $*" >&2; exit 1 ;;
    esac
    ;;
  annotate/helmrelease|annotate/helmchart)
    if [ "$2" = helmrelease ] && [ "$3" = forgejo-registry-provisioner ]; then
      for repo in $BATCH_TEST_REPOSITORIES; do
        if [ ! -f "$BATCH_TEST_DIR/finished-$repo" ]; then
          echo "provisioner reconciled before pipeline completion: $repo" >&2
          exit 1
        fi
      done
    fi
    case "$6" in
      reconcile.fluxcd.io/requestedAt=*) printf '%s' "${6#*=}" > "$BATCH_TEST_DIR/request-$2-$3" ;;
      *) echo "missing reconciliation annotation: $*" >&2; exit 1 ;;
    esac
    ;;
  get/helmchart)
    if [ ! -f "$BATCH_TEST_DIR/handoff" ]; then
      echo "listener chart reconciled before handoff" >&2
      exit 1
    fi
    for repo in $BATCH_TEST_REPOSITORIES; do
      if [ ! -f "$BATCH_TEST_DIR/finished-$repo" ]; then
        echo "listener chart reconciled before pipeline completion: $repo" >&2
        exit 1
      fi
    done
    stamp=""
    if [ -f "$BATCH_TEST_DIR/request-helmchart-$3" ]; then stamp=$(cat "$BATCH_TEST_DIR/request-helmchart-$3"); fi
    printf '{"metadata":{"generation":1,"annotations":{"reconcile.fluxcd.io/requestedAt":"%s"}},"status":{"observedGeneration":1,"lastHandledReconcileAt":"%s","conditions":[{"type":"Ready","status":"True"}]}}\n' "$stamp" "$stamp"
    ;;
  get/forgejoregistrycredentials)
    printf '%s\n' '{"status":{"conditions":[{"type":"Ready","status":"True"}]}}'
    ;;
  get/secret)
    if [ "$BATCH_TEST_DEPLOY_PLAN" = parallel ] && [ ! -f "$BATCH_TEST_DIR/suspended-git-event-listener" ]; then
      echo "listener was not suspended during handoff" >&2
      exit 1
    fi
    : > "$BATCH_TEST_DIR/handoff"
    printf '%s\n' '{"metadata":{"ownerReferences":[{"kind":"ForgejoRegistryCredentials","name":"registry","controller":true}]}}'
    ;;
  describe/pipelinerun)
    printf '%s\n' "pipeline failed"
    ;;
  *) echo "unexpected kubectl request: $*" >&2; exit 1 ;;
esac
`
	path := filepath.Join(dir, "kubectl")
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	runner := execx.Runner{Kubectl: path}
	return Orchestrator{
		Flux:      flux.New(runner),
		Pipelines: pipeline.Client{Runner: runner, ManifestRoot: dir},
	}, dir
}
