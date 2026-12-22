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
	"github.com/nguiland/cluster-toolkit/internal/pipeline"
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
    for repo in $BATCH_TEST_REPOSITORIES; do
      if [ ! -f "$BATCH_TEST_DIR/ready-$repo" ]; then
        echo "pipeline started before repositories were ready" >&2
        exit 1
      fi
    done
    name=$(head -n 1 "$3")
    cp "$3" "$BATCH_TEST_DIR/created-$name"
    printf '%s\n' "$name"
    ;;
  get/pipelinerun)
    printf '%s\n' '{"status":{"conditions":[{"type":"Succeeded","status":"True"}]}}'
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
		Pipelines: pipeline.Runner{Cmd: runner, ManifestRoot: dir},
	}, dir
}
