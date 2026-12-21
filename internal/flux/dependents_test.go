package flux

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/fluxcd/pkg/apis/meta"
	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func TestDependentPlan_DependenciesCrossNamespaces_ReturnTransitiveDependentsInOrder(t *testing.T) {
	root := resource.NewReference("platform", "forgejo", resource.TypeHelmRelease)
	middle := resource.NewReference("local", "middle", resource.TypeHelmRelease)
	provisioner := resource.NewReference("platform", "provisioner", resource.TypeHelmRelease)
	other := resource.NewReference("platform", "other", resource.TypeHelmRelease)
	unrelated := resource.NewReference("local", "unrelated", resource.TypeHelmRelease)
	all := dependencyGraph{
		middle:      {root},
		provisioner: {middle},
		other:       {root},
		unrelated:   nil,
	}
	plan, err := dependentPlan(root, all)
	if err != nil {
		t.Fatal(err)
	}
	got := plan.Ordered()
	positions := make(map[resource.Reference]int)
	for i, ref := range got {
		positions[ref] = i
	}
	if len(got) != 3 || positions[middle] >= positions[provisioner] {
		t.Fatalf("ordered = %v, want the three consumers with middle before provisioner", got)
	}
	if !reflect.DeepEqual(plan.Through(provisioner), []resource.Reference{middle, provisioner}) {
		t.Fatalf("staged resume = %v", plan.Through(provisioner))
	}
	if got := plan.Through(unrelated); len(got) != 0 {
		t.Fatalf("unrelated stage = %v", got)
	}
}

func TestDependentPlan_ReachableCycleExists_ReturnError(t *testing.T) {
	root := resource.NewReference("platform", "forgejo", resource.TypeHelmRelease)
	consumer := resource.NewReference("local", "consumer", resource.TypeHelmRelease)
	_, err := dependentPlan(root, dependencyGraph{root: {consumer}, consumer: {root}})
	if err == nil || !strings.Contains(err.Error(), "dependency cycle") {
		t.Fatalf("error = %v, want cycle", err)
	}
}

func TestDependsOnReferences_NamespacesAreImplicitOrExplicit_ResolveAndDeduplicateReferences(t *testing.T) {
	ref := resource.NewReference("local", "consumer", resource.TypeHelmRelease)
	got, err := dependsOnReferences(ref, []meta.DependencyReference{
		{Name: "local"},
		{Name: "remote", Namespace: "platform", ReadyExpr: "true"},
		{Name: "local"},
	})
	want := []resource.Reference{
		resource.NewReference("local", "local", resource.TypeHelmRelease),
		resource.NewReference("platform", "remote", resource.TypeHelmRelease),
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("dependencies = %v, error = %v; want %v", got, err, want)
	}
}

func TestDependents_NamespacesAreDuplicatedOrCrossReferenced_ListOnceAndFollowDependencies(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test kubectl uses a shell script")
	}
	dir := t.TempDir()
	t.Setenv("DEPENDENTS_TEST_DIR", dir)
	script := `#!/bin/sh
	printf '%s\n' "$4" >> "$DEPENDENTS_TEST_DIR/namespaces"
	case "$1/$2/$3/$4" in
	  get/helmrelease/-n/local)
	    printf '%s\n' '{"items":[{"metadata":{"name":"middle","namespace":"local"},"spec":{"dependsOn":[{"name":"forgejo","namespace":"platform"}]}}]}' ;;
	  get/helmrelease/-n/platform)
	    printf '%s\n' '{"items":[{"metadata":{"name":"provisioner","namespace":"platform"},"spec":{"dependsOn":[{"name":"middle","namespace":"local"}]}}]}' ;;
	  *) echo "unexpected request $*" >&2; exit 1 ;;
	esac
	`
	path := filepath.Join(dir, "kubectl")
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	client := New(execx.Runner{Kubectl: path})
	root := resource.NewReference("platform", "forgejo", resource.TypeHelmRelease)
	plan, err := client.Dependents(context.Background(), root, "local", "platform", "local")
	if err != nil {
		t.Fatal(err)
	}
	want := []resource.Reference{
		resource.NewReference("local", "middle", resource.TypeHelmRelease),
		resource.NewReference("platform", "provisioner", resource.TypeHelmRelease),
	}
	if !reflect.DeepEqual(plan.Ordered(), want) {
		t.Fatalf("ordered = %v, want %v", plan.Ordered(), want)
	}
	namespaces, err := os.ReadFile(filepath.Join(dir, "namespaces"))
	if err != nil || string(namespaces) != "local\nplatform\n" {
		t.Fatalf("queried namespaces = %q, error = %v", namespaces, err)
	}
}

func TestDependents_SearchNamespaceIsBlank_ReturnErrorBeforeQuery(t *testing.T) {
	client := New(execx.Runner{Kubectl: filepath.Join(t.TempDir(), "missing-kubectl")})
	target := resource.NewReference("platform", "forgejo", resource.TypeHelmRelease)
	for _, namespace := range []string{"", " \t\n", "\u00a0"} {
		_, err := client.Dependents(context.Background(), target, "local", namespace)
		if err == nil || err.Error() != "HelmRelease search namespace cannot be empty" {
			t.Errorf("namespace %q: error = %v, want namespace validation error", namespace, err)
		}
	}
}

func TestDependents_TargetIsKustomization_DiscoverDependentsAndDetectCycles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test kubectl uses a shell script")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "kubectl")
	script := `#!/bin/sh
	case "$1/$2/$3/$4" in
	  get/kustomization/-n/local) printf '%s\n' "$FLUX_TEST_LOCAL" ;;
	  get/kustomization/-n/platform) printf '%s\n' "$FLUX_TEST_PLATFORM" ;;
	  *) echo "unexpected request $*" >&2; exit 1 ;;
	esac
	`
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FLUX_TEST_LOCAL", `{"items":[{"metadata":{"name":"middle","namespace":"local"},"spec":{"dependsOn":[{"name":"root","namespace":"platform"}]}}]}`)
	client := New(execx.Runner{Kubectl: path})
	root := resource.NewReference("platform", "root", resource.TypeKustomization)
	middle := resource.NewReference("local", "middle", resource.TypeKustomization)
	last := resource.NewReference("platform", "last", resource.TypeKustomization)

	t.Run("ordered dependents", func(t *testing.T) {
		t.Setenv("FLUX_TEST_PLATFORM", `{"items":[{"metadata":{"name":"last","namespace":"platform"},"spec":{"dependsOn":[{"name":"middle","namespace":"local"}]}}]}`)
		plan, err := client.Dependents(context.Background(), root, "local", "platform", "local")
		want := []resource.Reference{middle, last}
		if err != nil || !reflect.DeepEqual(plan.Ordered(), want) || !reflect.DeepEqual(plan.Through(last), want) {
			t.Fatalf("ordered = %v, through = %v, error = %v; want %v", plan.Ordered(), plan.Through(last), err, want)
		}
	})
	t.Run("cycle", func(t *testing.T) {
		t.Setenv("FLUX_TEST_PLATFORM", `{"items":[{"metadata":{"name":"root","namespace":"platform"},"spec":{"dependsOn":[{"name":"middle","namespace":"local"}]}}]}`)
		_, err := client.Dependents(context.Background(), root, "local", "platform")
		if err == nil || !strings.Contains(err.Error(), "dependency cycle") ||
			!strings.Contains(err.Error(), root.String()) || !strings.Contains(err.Error(), middle.String()) {
			t.Fatalf("error = %v, want cycle identifying both resources", err)
		}
	})
}

func TestDependents_TargetTypeIsUnsupported_ReturnErrorBeforeQuery(t *testing.T) {
	client := New(execx.Runner{Kubectl: filepath.Join(t.TempDir(), "missing-kubectl")})
	target := resource.NewReference("platform", "secret", resource.TypeSecret)
	_, err := client.Dependents(context.Background(), target, "platform")
	if err == nil || !strings.Contains(err.Error(), "Unsupported Flux dependent resource type") {
		t.Fatalf("error = %v, want unsupported type error", err)
	}
}

func TestDependents_KustomizationSearchNamespaceIsBlank_ReturnErrorBeforeQuery(t *testing.T) {
	client := New(execx.Runner{Kubectl: filepath.Join(t.TempDir(), "missing-kubectl")})
	target := resource.NewReference("platform", "root", resource.TypeKustomization)
	_, err := client.Dependents(context.Background(), target, "local", " ")
	if err == nil || err.Error() != "Kustomization search namespace cannot be empty" {
		t.Fatalf("error = %v, want namespace validation error", err)
	}
}
