package flux

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/fluxcd/pkg/apis/meta"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type DependentPlan struct {
	graph   dependencyGraph
	ordered []resource.Reference
}

type dependentObject struct {
	Metadata metav1.ObjectMeta `json:"metadata"`
	Spec     struct {
		DependsOn []meta.DependencyReference `json:"dependsOn"`
	} `json:"spec"`
}

type dependentList struct {
	Items []dependentObject `json:"items"`
}

// Dependents follows dependsOn references to find transitive, same-kind Flux
// dependents among resources in the supplied namespaces. The target must be a
// HelmRelease or Kustomization.
func (c Client) Dependents(ctx context.Context, target resource.Reference, namespaces ...string) (DependentPlan, error) {
	kind, err := dependentResourceKind(target.Type)
	if err != nil {
		return DependentPlan{}, err
	}
	if target.Name == "" || target.Namespace == "" || len(namespaces) == 0 {
		return DependentPlan{}, fmt.Errorf("A namespaced %s target and namespace scope are required", kind)
	}
	for _, namespace := range namespaces {
		if strings.TrimSpace(namespace) == "" {
			return DependentPlan{}, fmt.Errorf("%s search namespace cannot be empty", kind)
		}
	}
	graph, err := c.collectDependencies(ctx, target.Type, kind, namespaces)
	if err != nil {
		return DependentPlan{}, err
	}
	return dependentPlan(target, graph)
}

func dependentResourceKind(resourceType resource.Type) (resource.Kind, error) {
	switch resourceType {
	case resource.TypeHelmRelease:
		return resource.KindHelmRelease, nil
	case resource.TypeKustomization:
		return resource.KindKustomization, nil
	default:
		return "", fmt.Errorf("Unsupported Flux dependent resource type %q", resourceType)
	}
}

func (c Client) collectDependencies(
	ctx context.Context,
	resourceType resource.Type,
	kind resource.Kind,
	namespaces []string,
) (dependencyGraph, error) {
	graph := make(dependencyGraph)
	seen := make(map[string]bool)
	for _, namespace := range namespaces {
		if seen[namespace] {
			continue
		}
		seen[namespace] = true
		if err := c.addDependencies(ctx, namespace, resourceType, kind, graph); err != nil {
			return nil, err
		}
	}
	return graph, nil
}

func (c Client) addDependencies(
	ctx context.Context,
	namespace string,
	resourceType resource.Type,
	kind resource.Kind,
	graph dependencyGraph,
) error {
	raw, err := kubectl.Get(ctx, c.Runner, resourceType,
		kubectl.OptionNamespace, namespace, kubectl.OptionOutput, kubectl.OutputJSON)
	if err != nil {
		return fmt.Errorf("Unable to list %ss in %s: %w", kind, namespace, err)
	}
	var list dependentList
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return fmt.Errorf("Unable to parse %ss in %s: %w", kind, namespace, err)
	}
	for _, item := range list.Items {
		if item.Metadata.Name == "" || item.Metadata.Namespace != namespace {
			return fmt.Errorf("Invalid %s identity in namespace %s", kind, namespace)
		}
		ref := resource.NewReference(namespace, item.Metadata.Name, resourceType)
		dependencies, err := dependsOnReferences(ref, item.Spec.DependsOn)
		if err != nil {
			return err
		}
		graph[ref] = dependencies
	}
	return nil
}

func dependentPlan(target resource.Reference, graph dependencyGraph) (DependentPlan, error) {
	reverse := reverseDependencies(graph)
	reachable := reachableDependents(target, reverse)
	subgraph := dependentSubgraph(graph, reachable)
	levels, err := subgraph.levels()
	if err != nil {
		return DependentPlan{}, err
	}
	plan := DependentPlan{graph: subgraph}
	for _, level := range levels {
		for _, ref := range level {
			if ref != target {
				plan.ordered = append(plan.ordered, ref)
			}
		}
	}
	return plan, nil
}

func reverseDependencies(graph dependencyGraph) dependencyGraph {
	reverse := make(dependencyGraph)
	for ref, dependencies := range graph {
		for _, dependency := range dependencies {
			reverse[dependency] = append(reverse[dependency], ref)
		}
	}
	return reverse
}

func reachableDependents(target resource.Reference, reverse dependencyGraph) map[resource.Reference]bool {
	reachable := map[resource.Reference]bool{target: true}
	queue := []resource.Reference{target}
	for len(queue) > 0 {
		ref := queue[0]
		queue = queue[1:]
		for _, dependent := range reverse[ref] {
			if !reachable[dependent] {
				reachable[dependent] = true
				queue = append(queue, dependent)
			}
		}
	}
	return reachable
}

func dependentSubgraph(graph dependencyGraph, reachable map[resource.Reference]bool) dependencyGraph {
	subgraph := make(dependencyGraph)
	for ref := range reachable {
		subgraph[ref] = nil
		for _, dependency := range graph[ref] {
			if reachable[dependency] {
				subgraph[ref] = append(subgraph[ref], dependency)
			}
		}
	}
	return subgraph
}

// Ordered returns discovered dependents after their prerequisites within the
// plan, excluding the original target.
func (p DependentPlan) Ordered() []resource.Reference {
	return p.ordered
}

// Through returns a dependent and its prerequisites within the plan in order,
// excluding the original target. It returns nil for references outside the
// plan or for the original target.
func (p DependentPlan) Through(target resource.Reference) []resource.Reference {
	if _, ok := p.graph[target]; !ok {
		return nil
	}
	required := make(map[resource.Reference]bool)
	var visit func(resource.Reference)
	visit = func(ref resource.Reference) {
		if required[ref] {
			return
		}
		required[ref] = true
		for _, dependency := range p.graph[ref] {
			visit(dependency)
		}
	}
	visit(target)
	var result []resource.Reference
	for _, ref := range p.ordered {
		if required[ref] {
			result = append(result, ref)
		}
	}
	return result
}
