package flux

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
	"github.com/nguiland/cluster-toolkit/internal/waiter"
)

func TestReportMissingResources_MissingSetChanges_ReportProgress(t *testing.T) {
	t.Setenv("TERM", "dumb")
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = writer
	t.Cleanup(func() {
		os.Stdout = stdout
		_ = reader.Close()
		_ = writer.Close()
	})
	var logs strings.Builder
	logx.SetOutputSink(func(data []byte) { _, _ = logs.Write(data) })
	t.Cleanup(func() { logx.SetOutputSink(nil) })

	monitor := waiter.NewMonitor(true)
	ctx := waiter.WithMonitor(context.Background(), monitor)
	monitor.Begin("discovery", "discovering Flux dependencies")
	a := resource.NewReference("local", "a", resource.TypeSecret)
	b := resource.NewReference("local", "b", resource.TypeConfigMap)
	release := resource.NewReference("platform", "forgejo", resource.TypeHelmRelease)
	var previous string
	for _, refs := range [][]resource.Reference{
		nil, {b, a}, {a, b}, {b}, nil, nil,
	} {
		previous = reportMissingResources(ctx, "discovery", release, refs, previous)
	}

	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	os.Stdout = stdout
	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(logs.String(), "Missing resources while discovering dependencies for helmrelease/forgejo in namespace platform: "); got != 2 {
		t.Fatalf("got %d missing-list logs, want 2: %s", got, logs.String())
	}
	if got := strings.Count(logs.String(), "No currently discovered resources are missing for helmrelease/forgejo in namespace platform"); got != 1 {
		t.Fatalf("got %d recovery logs, want 1: %s", got, logs.String())
	}
	for _, detail := range []string{
		"waiting for missing resources: " + b.String() + ", " + a.String(),
		"waiting for missing resources: " + b.String(),
		"discovering Flux dependencies",
	} {
		if !strings.Contains(string(output), detail) {
			t.Errorf("monitor output missing %q: %s", detail, output)
		}
	}
	if got := strings.Count(string(output), "waiting for missing resources:"); got != 2 {
		t.Errorf("got %d missing-list monitor updates, want 2: %s", got, output)
	}
	if got := strings.Count(string(output), "discovering Flux dependencies"); got != 2 {
		t.Errorf("got %d discovery details, want initial and restored: %s", got, output)
	}
}

func TestDiscoverDependencies_ReferencesAreDeclared_BuildOrderedGraph(t *testing.T) {
	kustomization := resource.NewReference("local", "forgejo-releases", resource.TypeKustomization)
	prerequisite := resource.NewReference("local", "keycloak", resource.TypeKustomization)
	release := resource.NewReference("platform", "forgejo", resource.TypeHelmRelease)
	dependency := resource.NewReference("platform", "keycloak", resource.TypeHelmRelease)
	git := resource.NewReference("local", "releases", resource.TypeGitRepository)
	chart := resource.NewReference("platform", "forgejo", resource.TypeOCIRepository)
	ssh := resource.NewReference("local", "ssh", resource.TypeSecret)
	values := resource.NewReference("platform", "forgejo-values", resource.TypeSecret)
	settings := resource.NewReference("local", "settings", resource.TypeConfigMap)

	objects := map[resource.Reference]string{
		kustomization: `{"spec":{"sourceRef":{"kind":"GitRepository","name":"releases"},"dependsOn":[{"name":"keycloak"}],"postBuild":{"substituteFrom":[{"kind":"ConfigMap","name":"settings"},{"kind":"Secret","name":"optional","optional":true}]}}}`,
		prerequisite:  `{"spec":{"sourceRef":{"kind":"GitRepository","name":"releases"}}}`,
		release:       `{"metadata":{"labels":{"kustomize.toolkit.fluxcd.io/name":"forgejo-releases","kustomize.toolkit.fluxcd.io/namespace":"local"}},"spec":{"dependsOn":[{"name":"keycloak"}],"chartRef":{"kind":"OCIRepository","name":"forgejo"},"valuesFrom":[{"kind":"Secret","name":"forgejo-values"}]}}`,
		dependency:    `{"spec":{"chartRef":{"kind":"OCIRepository","name":"forgejo"}}}`,
		git:           `{"spec":{"secretRef":{"name":"ssh"}}}`,
		chart:         `{"spec":{}}`,
		ssh:           "",
		values:        "",
		settings:      "",
	}
	graph, missing, err := discoverDependencies(context.Background(), []resource.Reference{kustomization, release}, fakeDependencyReader(objects))
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 0 || len(graph) != len(objects) {
		t.Fatalf("graph has %d nodes and missing %v, want %d nodes and none missing", len(graph), missing, len(objects))
	}
	levels, err := graph.levels()
	if err != nil {
		t.Fatal(err)
	}
	positions := make(map[resource.Reference]int)
	for i, level := range levels {
		for _, ref := range level {
			positions[ref] = i
		}
	}
	for _, pair := range [][2]resource.Reference{
		{ssh, git},
		{git, prerequisite},
		{prerequisite, release},
		{values, release},
		{dependency, release},
		{settings, kustomization},
	} {
		if positions[pair[0]] >= positions[pair[1]] {
			t.Errorf("%s must be before %s; levels: %v", pair[0], pair[1], levels)
		}
	}
}

func TestDiscoverDependencies_CycleAndMissingNodeExist_ReportCycle(t *testing.T) {
	a := resource.NewReference("local", "a", resource.TypeKustomization)
	b := resource.NewReference("local", "b", resource.TypeKustomization)
	objects := map[resource.Reference]string{
		a: `{"spec":{"sourceRef":{"kind":"GitRepository","name":"missing"},"dependsOn":[{"name":"b"}]}}`,
		b: `{"spec":{"sourceRef":{"kind":"GitRepository","name":"missing"},"dependsOn":[{"name":"a"}]}}`,
	}
	_, _, err := discoverDependencies(context.Background(), []resource.Reference{a}, fakeDependencyReader(objects))
	if err == nil || !strings.Contains(err.Error(), "Flux dependency cycle") ||
		!strings.Contains(err.Error(), a.String()) || !strings.Contains(err.Error(), b.String()) {
		t.Fatalf("error = %v, want cycle identifying both resources", err)
	}
}

func TestDiscoverDependencies_DependencyIsMissingOrAPIFails_DistinguishThem(t *testing.T) {
	root := resource.NewReference("local", "missing", resource.TypeKustomization)
	_, missing, err := discoverDependencies(context.Background(), []resource.Reference{root}, fakeDependencyReader(nil))
	if err != nil || len(missing) != 1 || missing[0] != root {
		t.Fatalf("missing = %v, error = %v", missing, err)
	}

	accessErr := errors.New("forbidden")
	_, _, err = discoverDependencies(context.Background(), []resource.Reference{root}, func(context.Context, resource.Reference) ([]byte, bool, error) {
		return nil, false, accessErr
	})
	if !errors.Is(err, accessErr) {
		t.Fatalf("error = %v, want API error", err)
	}
}

func TestDeclaredDependencies_CustomReadinessExpressionIsProvided_ReturnError(t *testing.T) {
	for _, kind := range []resource.Type{resource.TypeKustomization, resource.TypeHelmRelease} {
		ref := resource.NewReference("local", "a", kind)
		_, err := declaredDependencies(ref, []byte(`{"spec":{"dependsOn":[{"name":"b","readyExpr":"true"}]}}`))
		if err == nil || !strings.Contains(err.Error(), "readiness expressions") {
			t.Errorf("%s: error = %v, want unsupported readiness error", kind, err)
		}
	}
}

func TestDeclaredDependencies_ResourceReferencesAreProvided_CollectRequiredReferences(t *testing.T) {
	tests := []struct {
		name string
		kind resource.Type
		raw  string
		want []resource.Reference
	}{
		{
			"kustomization", resource.TypeKustomization,
			`{"spec":{"sourceRef":{"kind":"GitRepository","name":"source","namespace":"shared"},"decryption":{"secretRef":{"name":"sops"}},"postBuild":{"substituteFrom":[{"kind":"ConfigMap","name":"config"},{"kind":"Secret","name":"ignored","optional":true}]}}}`,
			[]resource.Reference{
				resource.NewReference("shared", "source", resource.TypeGitRepository),
				resource.NewReference("local", "config", resource.TypeConfigMap),
				resource.NewReference("local", "sops", resource.TypeSecret),
			},
		},
		{
			"helm chart template", resource.TypeHelmRelease,
			`{"spec":{"chart":{"spec":{"sourceRef":{"kind":"HelmRepository","name":"charts","namespace":"shared"}}},"valuesFrom":[{"kind":"Secret","name":"values"},{"kind":"ConfigMap","name":"ignored","optional":true}]}}`,
			[]resource.Reference{
				resource.NewReference("shared", "charts", resource.TypeHelmRepository),
				resource.NewReference("local", "values", resource.TypeSecret),
			},
		},
		{
			"helm chart reference", resource.TypeHelmRelease,
			`{"spec":{"chartRef":{"kind":"OCIRepository","name":"chart","namespace":"shared"}}}`,
			[]resource.Reference{resource.NewReference("shared", "chart", resource.TypeOCIRepository)},
		},
		{
			"git repository", resource.TypeGitRepository,
			`{"spec":{"secretRef":{"name":"auth"},"verify":{"secretRef":{"name":"verify"}}}}`,
			[]resource.Reference{
				resource.NewReference("local", "auth", resource.TypeSecret),
				resource.NewReference("local", "verify", resource.TypeSecret),
			},
		},
		{
			"oci repository", resource.TypeOCIRepository,
			`{"spec":{"secretRef":{"name":"auth"},"certSecretRef":{"name":"cert"},"verify":{"secretRef":{"name":"verify"}}}}`,
			[]resource.Reference{
				resource.NewReference("local", "auth", resource.TypeSecret),
				resource.NewReference("local", "cert", resource.TypeSecret),
				resource.NewReference("local", "verify", resource.TypeSecret),
			},
		},
		{
			"helm repository", resource.TypeHelmRepository,
			`{"spec":{"secretRef":{"name":"auth"},"certSecretRef":{"name":"cert"}}}`,
			[]resource.Reference{
				resource.NewReference("local", "auth", resource.TypeSecret),
				resource.NewReference("local", "cert", resource.TypeSecret),
			},
		},
		{
			"bucket", resource.TypeBucket,
			`{"spec":{"secretRef":{"name":"auth"},"certSecretRef":{"name":"cert"}}}`,
			[]resource.Reference{
				resource.NewReference("local", "auth", resource.TypeSecret),
				resource.NewReference("local", "cert", resource.TypeSecret),
			},
		},
		{
			"helm chart", resource.TypeHelmChart,
			`{"spec":{"sourceRef":{"kind":"HelmRepository","name":"charts"}}}`,
			[]resource.Reference{resource.NewReference("local", "charts", resource.TypeHelmRepository)},
		},
		{"optional fields absent", resource.TypeOCIRepository, `{"spec":{}}`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ref := resource.NewReference("local", "example", tt.kind)
			got, err := declaredDependencies(ref, []byte(tt.raw))
			if err != nil || !slices.Equal(got, tt.want) {
				t.Fatalf("dependencies = %v, error = %v; want %v", got, err, tt.want)
			}
		})
	}
}

func TestDeclaredDependencies_ResourceIsInvalid_ReturnError(t *testing.T) {
	for _, raw := range []string{
		`{"spec":{"chart":{}}}`,
		`{"spec":{"chartRef":{"kind":"Unsupported","name":"chart"}}}`,
		`{"spec":`,
	} {
		ref := resource.NewReference("local", "example", resource.TypeHelmRelease)
		if _, err := declaredDependencies(ref, []byte(raw)); err == nil {
			t.Errorf("expected error for %s", raw)
		}
	}
}

func TestDeclaredDependencies_JSONIsInvalid_ReturnDecodeError(t *testing.T) {
	ref := resource.NewReference("local", "example", resource.TypeHelmRelease)
	_, err := declaredDependencies(ref, []byte(`{"spec":`))
	var syntaxErr *json.SyntaxError
	if err == nil || !strings.HasPrefix(err.Error(), "Unable to decode Flux resource "+ref.String()+": ") ||
		!errors.As(err, &syntaxErr) {
		t.Fatalf("error = %v, want resource decode error wrapping JSON syntax error", err)
	}
}

func TestDependencyReady_StatusIsStaleOrNotReady_RequireCurrentReadyStatus(t *testing.T) {
	ref := resource.NewReference("platform", "forgejo", resource.TypeHelmRelease)
	for _, tt := range []struct {
		generation, observed int
		status               string
		want                 bool
	}{
		{2, 1, "True", false},
		{2, 2, "False", false},
		{2, 2, "True", true},
	} {
		raw := fmt.Sprintf(`{"metadata":{"generation":%d},"status":{"observedGeneration":%d,"conditions":[{"type":"Ready","status":%q}]}}`, tt.generation, tt.observed, tt.status)
		got, err := dependencyReady(ref, []byte(raw))
		if err != nil || got != tt.want {
			t.Errorf("generation %d, observed %d, status %s: got %v, error %v", tt.generation, tt.observed, tt.status, got, err)
		}
	}
}

func TestDependencyReady_ConditionTimestampIsInvalid_ReturnDecodeError(t *testing.T) {
	ref := resource.NewReference("platform", "forgejo", resource.TypeHelmRelease)
	raw := `{"metadata":{"generation":1},"status":{"observedGeneration":1,"conditions":[{"type":"Ready","status":"True","lastTransitionTime":"invalid"}]}}`
	_, err := dependencyReady(ref, []byte(raw))
	if err == nil || !strings.Contains(err.Error(), "Unable to parse status of "+ref.String()) || !strings.Contains(err.Error(), "invalid") {
		t.Fatalf("error = %v, want status decoding error", err)
	}
}

func TestDependencyReady_RepositoryUsesOCI_UseExistence(t *testing.T) {
	ref := resource.NewReference("platform", "registry", resource.TypeHelmRepository)
	got, err := dependencyReady(ref, []byte(`{"spec":{"type":"oci"}}`))
	if err != nil || !got {
		t.Fatalf("ready = %v, error = %v; want ready", got, err)
	}
	got, err = dependencyReady(ref, []byte(`{"spec":{"type":"default"}}`))
	if err != nil || got {
		t.Fatalf("HTTP repository ready = %v, error = %v; want not ready", got, err)
	}
}

func TestDependencySnapshot_ResourceIdentityGenerationOrOwnerChanges_DetectChanges(t *testing.T) {
	ref := resource.NewReference("platform", "forgejo", resource.TypeHelmRelease)
	original := []byte(`{"metadata":{"uid":"first","generation":1,"labels":{"kustomize.toolkit.fluxcd.io/name":"owner","kustomize.toolkit.fluxcd.io/namespace":"local"}}}`)
	snapshot, err := readSnapshot(ref, original)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name string
		raw  string
		want bool
	}{
		{"unchanged", string(original), false},
		{"recreated", strings.Replace(string(original), `"first"`, `"second"`, 1), true},
		{"spec changed", strings.Replace(string(original), `"generation":1`, `"generation":2`, 1), true},
		{"owner changed", strings.Replace(string(original), `"owner"`, `"other"`, 1), true},
		{"missing metadata", `{}`, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := checkSnapshot(ref, []byte(tt.raw), snapshot); (err != nil) != tt.want {
				t.Fatalf("error = %v, want error %v", err, tt.want)
			}
		})
	}
}

func TestWaitDependencyLevels_MultipleLevelsContainIndependentDependencies_LimitParallelismAndRespectOrder(t *testing.T) {
	var first []resource.Reference
	for i := 0; i < concurrencyDependencyWait+1; i++ {
		first = append(first, resource.NewReference("local", fmt.Sprint(i), resource.TypeSecret))
	}
	last := resource.NewReference("local", "dependent", resource.TypeSecret)
	started := make(chan resource.Reference, len(first)+1)
	unblock := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- waitDependencyLevels(context.Background(), [][]resource.Reference{first, {last}}, func(_ context.Context, ref resource.Reference) error {
			started <- ref
			<-unblock
			return nil
		})
	}()
	defer close(unblock)

	for range concurrencyDependencyWait {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("parallel waits did not start")
		}
	}
	select {
	case ref := <-started:
		t.Fatalf("wait started beyond concurrency limit: %s", ref)
	case <-time.After(50 * time.Millisecond):
	}
	for range concurrencyDependencyWait {
		unblock <- struct{}{}
	}
	select {
	case ref := <-started:
		if ref != first[len(first)-1] {
			t.Fatalf("started %s before preceding level completed", ref)
		}
	case <-time.After(time.Second):
		t.Fatal("remaining prerequisite did not start")
	}
	unblock <- struct{}{}
	select {
	case ref := <-started:
		if ref != last {
			t.Fatalf("started %s, want %s", ref, last)
		}
	case <-time.After(time.Second):
		t.Fatal("dependent did not start")
	}
	unblock <- struct{}{}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestWaitDependencyLevels_OneWaitFails_CancelPeersAndStopFollowingLevels(t *testing.T) {
	blocked := resource.NewReference("local", "blocked", resource.TypeSecret)
	failing := resource.NewReference("local", "failing", resource.TypeSecret)
	next := resource.NewReference("local", "next", resource.TypeSecret)
	started := make(chan struct{})
	failure := errors.New("failure")
	var nextStarted atomic.Bool
	err := waitDependencyLevels(context.Background(), [][]resource.Reference{{blocked, failing}, {next}},
		func(ctx context.Context, ref resource.Reference) error {
			switch ref {
			case blocked:
				close(started)
				<-ctx.Done()
				return ctx.Err()
			case failing:
				<-started
				return failure
			default:
				nextStarted.Store(true)
				return nil
			}
		})
	if !errors.Is(err, failure) || nextStarted.Load() {
		t.Fatalf("error = %v, later level started = %v", err, nextStarted.Load())
	}
}

func TestWaitDependencies_ReleaseInitiallyDoesNotExist_UseBootstrapAndRetry(t *testing.T) {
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
	client := New(execx.Runner{Kubectl: path})
	release := resource.NewReference("platform", "forgejo", resource.TypeHelmRelease)
	bootstrap := resource.NewReference("local", "forgejo-releases", resource.TypeKustomization)
	if err := client.WaitDependencies(context.Background(), release, bootstrap, "10s"); err != nil {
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

func fakeDependencyReader(objects map[resource.Reference]string) dependencyReader {
	return func(_ context.Context, ref resource.Reference) ([]byte, bool, error) {
		content, ok := objects[ref]
		return []byte(content), ok, nil
	}
}
