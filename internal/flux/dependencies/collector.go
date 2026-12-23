package dependencies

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

type collector struct {
	ref          resource.Reference
	dependencies []resource.Reference
}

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
		dependency := resource.NewReference(namespace, item.Name, ref.Kind)
		if !slices.Contains(dependencies, dependency) {
			dependencies = append(dependencies, dependency)
		}
	}
	return dependencies, nil
}

func declaredDependencies(ref resource.Reference, raw []byte) ([]resource.Reference, error) {
	if ref.Kind == resource.KindSecret || ref.Kind == resource.KindConfigMap {
		return nil, nil
	}
	collector := collector{ref: ref}
	if err := collector.collect(raw); err != nil {
		return nil, err
	}
	return collector.dependencies, nil
}

func decodeAndCollect[T any](ref resource.Reference, raw []byte, collect func(T) error) error {
	var object T
	if err := json.Unmarshal(raw, &object); err != nil {
		return fmt.Errorf("Unable to decode Flux resource %s: %w", ref, err)
	}
	return collect(object)
}

func (c *collector) collect(raw []byte) error {
	switch c.ref.Kind {
	case resource.KindKustomization:
		return decodeAndCollect(c.ref, raw, c.collectKustomization)
	case resource.KindHelmRelease:
		return decodeAndCollect(c.ref, raw, c.collectHelmRelease)
	case resource.KindGitRepository:
		return decodeAndCollect(c.ref, raw, c.collectGitRepository)
	case resource.KindOCIRepository:
		return decodeAndCollect(c.ref, raw, c.collectOCIRepository)
	case resource.KindHelmRepository:
		return decodeAndCollect(c.ref, raw, c.collectHelmRepository)
	case resource.KindBucket:
		return decodeAndCollect(c.ref, raw, c.collectBucket)
	case resource.KindHelmChart:
		return decodeAndCollect(c.ref, raw, c.collectHelmChart)
	default:
		return fmt.Errorf("Unsupported dependency kind %s", c.ref.Kind.Lower())
	}
}

func (c *collector) collectGitRepository(object sourcev1.GitRepository) error {
	var verify *meta.LocalObjectReference
	if object.Spec.Verification != nil {
		verify = &object.Spec.Verification.SecretRef
	}
	return c.addSecrets(object.Spec.SecretRef, verify)
}

func (c *collector) collectOCIRepository(object sourcev1.OCIRepository) error {
	var verify *meta.LocalObjectReference
	if object.Spec.Verify != nil {
		verify = object.Spec.Verify.SecretRef
	}
	return c.addSecrets(object.Spec.SecretRef, object.Spec.CertSecretRef, verify)
}

func (c *collector) collectHelmRepository(object sourcev1.HelmRepository) error {
	return c.addSecrets(object.Spec.SecretRef, object.Spec.CertSecretRef)
}

func (c *collector) collectBucket(object sourcev1.Bucket) error {
	return c.addSecrets(object.Spec.SecretRef, object.Spec.CertSecretRef)
}

func (c *collector) collectHelmChart(object sourcev1.HelmChart) error {
	source := object.Spec.SourceRef
	return c.addKind(source.Kind, source.Name, "")
}

func (c *collector) collectKustomization(object kustomizev1.Kustomization) error {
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

func (c *collector) collectHelmRelease(object helmv2.HelmRelease) error {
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

func (c *collector) addDependsOn(items []meta.DependencyReference) error {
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

func (c *collector) addSecrets(items ...*meta.LocalObjectReference) error {
	for _, item := range items {
		if item != nil && item.Name != "" {
			if err := c.add(resource.KindSecret, item.Name, ""); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *collector) addKind(kind, name, namespace string) error {
	resourceKind := resource.Kind(kind)
	switch resourceKind {
	case resource.KindGitRepository, resource.KindOCIRepository, resource.KindHelmRepository,
		resource.KindHelmChart, resource.KindBucket, resource.KindSecret, resource.KindConfigMap:
	default:
		return fmt.Errorf("Unsupported dependency kind %q referenced by %s", kind, c.ref)
	}
	return c.add(resourceKind, name, namespace)
}

func (c *collector) add(kind resource.Kind, name, namespace string) error {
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
