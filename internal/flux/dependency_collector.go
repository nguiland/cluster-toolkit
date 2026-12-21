package flux

import (
	"encoding/json"
	"fmt"
	"slices"

	helmv2 "github.com/fluxcd/helm-controller/api/v2"
	kustomizev1 "github.com/fluxcd/kustomize-controller/api/v1"
	"github.com/fluxcd/pkg/apis/meta"
	sourcev1 "github.com/fluxcd/source-controller/api/v1"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func dependsOnReferences(ref resource.Reference, items []meta.DependencyReference) ([]resource.Reference, error) {
	var dependencies []resource.Reference
	for _, item := range items {
		if item.Name == "" {
			return nil, fmt.Errorf("Dependency of %s has no name", ref)
		}
		namespace := item.Namespace
		if namespace == "" {
			namespace = ref.Namespace
		}
		dependency := resource.NewReference(namespace, item.Name, ref.Type)
		if !slices.Contains(dependencies, dependency) {
			dependencies = append(dependencies, dependency)
		}
	}
	return dependencies, nil
}

func declaredDependencies(ref resource.Reference, raw []byte) ([]resource.Reference, error) {
	if ref.Type == resource.TypeSecret || ref.Type == resource.TypeConfigMap {
		return nil, nil
	}
	collector := dependencyCollector{ref: ref}
	if err := collector.collect(raw); err != nil {
		return nil, err
	}
	return collector.dependencies, nil
}

type dependencyCollector struct {
	ref          resource.Reference
	dependencies []resource.Reference
}

func collectTypedDependency[T any](ref resource.Reference, raw []byte, collect func(T) error) error {
	var object T
	if err := json.Unmarshal(raw, &object); err != nil {
		return fmt.Errorf("Unable to parse dependency %s: %w", ref, err)
	}
	return collect(object)
}

func (c *dependencyCollector) collect(raw []byte) error {
	switch c.ref.Type {
	case resource.TypeKustomization:
		return collectTypedDependency(c.ref, raw, c.collectKustomization)
	case resource.TypeHelmRelease:
		return collectTypedDependency(c.ref, raw, c.collectHelmRelease)
	case resource.TypeGitRepository:
		return collectTypedDependency(c.ref, raw, c.collectGitRepository)
	case resource.TypeOCIRepository:
		return collectTypedDependency(c.ref, raw, c.collectOCIRepository)
	case resource.TypeHelmRepository:
		return collectTypedDependency(c.ref, raw, c.collectHelmRepository)
	case resource.TypeBucket:
		return collectTypedDependency(c.ref, raw, c.collectBucket)
	case resource.TypeHelmChart:
		return collectTypedDependency(c.ref, raw, c.collectHelmChart)
	default:
		return fmt.Errorf("Unsupported dependency type %s", c.ref.Type)
	}
}

func (c *dependencyCollector) collectGitRepository(object sourcev1.GitRepository) error {
	var verify *meta.LocalObjectReference
	if object.Spec.Verification != nil {
		verify = &object.Spec.Verification.SecretRef
	}
	return c.addSecrets(object.Spec.SecretRef, verify)
}

func (c *dependencyCollector) collectOCIRepository(object sourcev1.OCIRepository) error {
	var verify *meta.LocalObjectReference
	if object.Spec.Verify != nil {
		verify = object.Spec.Verify.SecretRef
	}
	return c.addSecrets(object.Spec.SecretRef, object.Spec.CertSecretRef, verify)
}

func (c *dependencyCollector) collectHelmRepository(object sourcev1.HelmRepository) error {
	return c.addSecrets(object.Spec.SecretRef, object.Spec.CertSecretRef)
}

func (c *dependencyCollector) collectBucket(object sourcev1.Bucket) error {
	return c.addSecrets(object.Spec.SecretRef, object.Spec.CertSecretRef)
}

func (c *dependencyCollector) collectHelmChart(object sourcev1.HelmChart) error {
	source := object.Spec.SourceRef
	return c.addKind(source.Kind, source.Name, "")
}

func (c *dependencyCollector) collectKustomization(object kustomizev1.Kustomization) error {
	if err := c.addDependsOn(object.Spec.DependsOn); err != nil {
		return err
	}
	source := object.Spec.SourceRef
	if err := c.addKind(source.Kind, source.Name, source.Namespace); err != nil {
		return err
	}
	if object.Spec.PostBuild != nil {
		for _, item := range object.Spec.PostBuild.SubstituteFrom {
			if !item.Optional {
				if err := c.addKind(item.Kind, item.Name, ""); err != nil {
					return err
				}
			}
		}
	}
	if object.Spec.Decryption != nil {
		return c.addSecrets(object.Spec.Decryption.SecretRef)
	}
	return nil
}

func (c *dependencyCollector) collectHelmRelease(object helmv2.HelmRelease) error {
	if err := c.addDependsOn(object.Spec.DependsOn); err != nil {
		return err
	}
	var kind, name, namespace string
	if object.Spec.ChartRef != nil && object.Spec.ChartRef.Name != "" {
		kind, name, namespace = object.Spec.ChartRef.Kind, object.Spec.ChartRef.Name, object.Spec.ChartRef.Namespace
	} else if object.Spec.Chart != nil && object.Spec.Chart.Spec.SourceRef != nil {
		source := object.Spec.Chart.Spec.SourceRef
		kind, name, namespace = source.Kind, source.Name, source.Namespace
	}
	if err := c.addKind(kind, name, namespace); err != nil {
		return err
	}
	for _, item := range object.Spec.ValuesFrom {
		if !item.Optional {
			if err := c.addKind(item.Kind, item.Name, ""); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *dependencyCollector) addDependsOn(items []meta.DependencyReference) error {
	for _, item := range items {
		if item.ReadyExpr != "" {
			return fmt.Errorf("Custom dependency readiness expressions are unsupported for %s", c.ref)
		}
	}
	dependencies, err := dependsOnReferences(c.ref, items)
	if err != nil {
		return err
	}
	c.dependencies = append(c.dependencies, dependencies...)
	return nil
}

func (c *dependencyCollector) addSecrets(items ...*meta.LocalObjectReference) error {
	for _, item := range items {
		if item != nil && item.Name != "" {
			if err := c.add(resource.TypeSecret, item.Name, ""); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *dependencyCollector) addKind(kind, name, namespace string) error {
	var resourceType resource.Type
	switch resource.Kind(kind) {
	case resource.KindGitRepository:
		resourceType = resource.TypeGitRepository
	case resource.KindOCIRepository:
		resourceType = resource.TypeOCIRepository
	case resource.KindHelmRepository:
		resourceType = resource.TypeHelmRepository
	case resource.KindHelmChart:
		resourceType = resource.TypeHelmChart
	case resource.KindBucket:
		resourceType = resource.TypeBucket
	case resource.KindSecret:
		resourceType = resource.TypeSecret
	case resource.KindConfigMap:
		resourceType = resource.TypeConfigMap
	default:
		return fmt.Errorf("Unsupported dependency kind %q referenced by %s", kind, c.ref)
	}
	return c.add(resourceType, name, namespace)
}

func (c *dependencyCollector) add(kind resource.Type, name, namespace string) error {
	if name == "" {
		return fmt.Errorf("Dependency of %s has no name", c.ref)
	}
	if namespace == "" {
		namespace = c.ref.Namespace
	}
	dependency := resource.NewReference(namespace, name, kind)
	if !slices.Contains(c.dependencies, dependency) {
		c.dependencies = append(c.dependencies, dependency)
	}
	return nil
}
