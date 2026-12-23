package dependencies

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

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
	a := resource.NewReference("local", "a", resource.KindSecret)
	b := resource.NewReference("local", "b", resource.KindConfigMap)
	release := resource.NewReference("platform", "forgejo", resource.KindHelmRelease)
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
	kustomization := resource.NewReference("local", "forgejo-releases", resource.KindKustomization)
	prerequisite := resource.NewReference("local", "keycloak", resource.KindKustomization)
	release := resource.NewReference("platform", "forgejo", resource.KindHelmRelease)
	dependency := resource.NewReference("platform", "keycloak", resource.KindHelmRelease)
	git := resource.NewReference("local", "releases", resource.KindGitRepository)
	chart := resource.NewReference("platform", "forgejo", resource.KindOCIRepository)
	ssh := resource.NewReference("local", "ssh", resource.KindSecret)
	values := resource.NewReference("platform", "forgejo-values", resource.KindSecret)
	settings := resource.NewReference("local", "settings", resource.KindConfigMap)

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
	graph, missing, err := discover(context.Background(), []resource.Reference{kustomization, release}, fakeDependencyReader(objects))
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
	a := resource.NewReference("local", "a", resource.KindKustomization)
	b := resource.NewReference("local", "b", resource.KindKustomization)
	objects := map[resource.Reference]string{
		a: `{"spec":{"sourceRef":{"kind":"GitRepository","name":"missing"},"dependsOn":[{"name":"b"}]}}`,
		b: `{"spec":{"sourceRef":{"kind":"GitRepository","name":"missing"},"dependsOn":[{"name":"a"}]}}`,
	}
	_, _, err := discover(context.Background(), []resource.Reference{a}, fakeDependencyReader(objects))
	if err == nil || !strings.Contains(err.Error(), "Flux dependency cycle") ||
		!strings.Contains(err.Error(), a.String()) || !strings.Contains(err.Error(), b.String()) {
		t.Fatalf("error = %v, want cycle identifying both resources", err)
	}
}

func TestDiscoverDependencies_DependencyIsMissingOrAPIFails_DistinguishThem(t *testing.T) {
	root := resource.NewReference("local", "missing", resource.KindKustomization)
	_, missing, err := discover(context.Background(), []resource.Reference{root}, fakeDependencyReader(nil))
	if err != nil || len(missing) != 1 || missing[0] != root {
		t.Fatalf("missing = %v, error = %v", missing, err)
	}

	accessErr := errors.New("forbidden")
	_, _, err = discover(context.Background(), []resource.Reference{root}, func(context.Context, resource.Reference) ([]byte, bool, error) {
		return nil, false, accessErr
	})
	if !errors.Is(err, accessErr) {
		t.Fatalf("error = %v, want API error", err)
	}
}

func TestDeclaredDependencies_CustomReadinessExpressionIsProvided_ReturnError(t *testing.T) {
	for _, kind := range []resource.Kind{resource.KindKustomization, resource.KindHelmRelease} {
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
		kind resource.Kind
		raw  string
		want []resource.Reference
	}{
		{
			"kustomization", resource.KindKustomization,
			`{"spec":{"sourceRef":{"kind":"GitRepository","name":"source","namespace":"shared"},"decryption":{"secretRef":{"name":"sops"}},"postBuild":{"substituteFrom":[{"kind":"ConfigMap","name":"config"},{"kind":"Secret","name":"ignored","optional":true}]}}}`,
			[]resource.Reference{
				resource.NewReference("shared", "source", resource.KindGitRepository),
				resource.NewReference("local", "config", resource.KindConfigMap),
				resource.NewReference("local", "sops", resource.KindSecret),
			},
		},
		{
			"helm chart template", resource.KindHelmRelease,
			`{"spec":{"chart":{"spec":{"sourceRef":{"kind":"HelmRepository","name":"charts","namespace":"shared"}}},"valuesFrom":[{"kind":"Secret","name":"values"},{"kind":"ConfigMap","name":"ignored","optional":true}]}}`,
			[]resource.Reference{
				resource.NewReference("shared", "charts", resource.KindHelmRepository),
				resource.NewReference("local", "values", resource.KindSecret),
			},
		},
		{
			"helm chart reference", resource.KindHelmRelease,
			`{"spec":{"chartRef":{"kind":"OCIRepository","name":"chart","namespace":"shared"}}}`,
			[]resource.Reference{resource.NewReference("shared", "chart", resource.KindOCIRepository)},
		},
		{
			"git repository", resource.KindGitRepository,
			`{"spec":{"secretRef":{"name":"auth"},"verify":{"secretRef":{"name":"verify"}}}}`,
			[]resource.Reference{
				resource.NewReference("local", "auth", resource.KindSecret),
				resource.NewReference("local", "verify", resource.KindSecret),
			},
		},
		{
			"oci repository", resource.KindOCIRepository,
			`{"spec":{"secretRef":{"name":"auth"},"certSecretRef":{"name":"cert"},"verify":{"secretRef":{"name":"verify"}}}}`,
			[]resource.Reference{
				resource.NewReference("local", "auth", resource.KindSecret),
				resource.NewReference("local", "cert", resource.KindSecret),
				resource.NewReference("local", "verify", resource.KindSecret),
			},
		},
		{
			"helm repository", resource.KindHelmRepository,
			`{"spec":{"secretRef":{"name":"auth"},"certSecretRef":{"name":"cert"}}}`,
			[]resource.Reference{
				resource.NewReference("local", "auth", resource.KindSecret),
				resource.NewReference("local", "cert", resource.KindSecret),
			},
		},
		{
			"bucket", resource.KindBucket,
			`{"spec":{"secretRef":{"name":"auth"},"certSecretRef":{"name":"cert"}}}`,
			[]resource.Reference{
				resource.NewReference("local", "auth", resource.KindSecret),
				resource.NewReference("local", "cert", resource.KindSecret),
			},
		},
		{
			"helm chart", resource.KindHelmChart,
			`{"spec":{"sourceRef":{"kind":"HelmRepository","name":"charts"}}}`,
			[]resource.Reference{resource.NewReference("local", "charts", resource.KindHelmRepository)},
		},
		{"optional fields absent", resource.KindOCIRepository, `{"spec":{}}`, nil},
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
		ref := resource.NewReference("local", "example", resource.KindHelmRelease)
		if _, err := declaredDependencies(ref, []byte(raw)); err == nil {
			t.Errorf("expected error for %s", raw)
		}
	}
}

func TestDeclaredDependencies_JSONIsInvalid_ReturnDecodeError(t *testing.T) {
	ref := resource.NewReference("local", "example", resource.KindHelmRelease)
	_, err := declaredDependencies(ref, []byte(`{"spec":`))
	var syntaxErr *json.SyntaxError
	if err == nil || !strings.HasPrefix(err.Error(), "Unable to decode Flux resource "+ref.String()+": ") ||
		!errors.As(err, &syntaxErr) {
		t.Fatalf("error = %v, want resource decode error wrapping JSON syntax error", err)
	}
}

func fakeDependencyReader(objects map[resource.Reference]string) dependencyReader {
	return func(_ context.Context, ref resource.Reference) ([]byte, bool, error) {
		content, ok := objects[ref]
		return []byte(content), ok, nil
	}
}
