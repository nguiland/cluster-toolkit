package dependencies

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/nguiland/cluster-toolkit/internal/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	labelKustomizationName      = "kustomize.toolkit.fluxcd.io/name"
	labelKustomizationNamespace = "kustomize.toolkit.fluxcd.io/namespace"
)

type dependencyReader func(context.Context, resource.Reference) ([]byte, bool, error)

func discover(
	ctx context.Context,
	roots []resource.Reference,
	read dependencyReader,
) (graph, []resource.Reference, error) {
	d := discovery{
		read:  read,
		graph: make(graph),
		seen:  make(map[resource.Reference]bool),
	}
	for _, root := range roots {
		if err := d.visit(ctx, root); err != nil {
			return nil, nil, err
		}
	}
	if _, err := d.graph.levels(); err != nil {
		return nil, nil, err
	}
	return d.graph, d.missing, nil
}

type discovery struct {
	read    dependencyReader
	graph   graph
	seen    map[resource.Reference]bool
	missing []resource.Reference
}

func (d *discovery) visit(ctx context.Context, ref resource.Reference) error {
	if d.seen[ref] {
		return nil
	}
	d.seen[ref] = true
	raw, found, err := d.read(ctx, ref)
	if err != nil {
		return fmt.Errorf("Unable to read dependency %s: %w", ref, err)
	}
	if !found {
		d.missing = append(d.missing, ref)
		return nil
	}
	dependencies, err := declaredDependencies(ref, raw)
	if err != nil {
		return err
	}
	if ref.Kind == resource.KindHelmRelease {
		dependencies, err = d.addOwnerPrerequisites(ctx, ref, raw, dependencies)
		if err != nil {
			return err
		}
	}
	d.graph[ref] = dependencies
	for _, dependency := range dependencies {
		if err := d.visit(ctx, dependency); err != nil {
			return err
		}
	}
	return nil
}

func (d *discovery) addOwnerPrerequisites(
	ctx context.Context,
	ref resource.Reference,
	raw []byte,
	dependencies []resource.Reference,
) ([]resource.Reference, error) {
	owner, found, err := managingKustomization(ref, raw)
	if err != nil {
		return nil, err
	}
	if !found {
		return dependencies, nil
	}
	if err := d.visit(ctx, owner); err != nil {
		return nil, err
	}
	for _, prerequisite := range d.graph[owner] {
		if !slices.Contains(dependencies, prerequisite) {
			dependencies = append(dependencies, prerequisite)
		}
	}
	return dependencies, nil
}

func managingKustomization(ref resource.Reference, raw []byte) (resource.Reference, bool, error) {
	var object metav1.PartialObjectMetadata
	if err := json.Unmarshal(raw, &object); err != nil {
		return resource.Reference{}, false, fmt.Errorf("Unable to parse %s: %w", ref, err)
	}
	name := object.Labels[labelKustomizationName]
	namespace := object.Labels[labelKustomizationNamespace]
	if name == "" && namespace == "" {
		return resource.Reference{}, false, nil
	}
	if name == "" || namespace == "" {
		return resource.Reference{}, false, fmt.Errorf("Incomplete Flux Kustomization labels on %s", ref)
	}
	return resource.NewReference(namespace, name, resource.KindKustomization), true, nil
}
