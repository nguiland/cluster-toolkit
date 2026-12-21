package flux

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/nguiland/cluster-toolkit/internal/resource"
)

type dependencyReference struct {
	Kind      resource.Kind `json:"kind"`
	Name      string        `json:"name"`
	Namespace string        `json:"namespace"`
	Optional  bool          `json:"optional"`
	ReadyExpr string        `json:"readyExpr"`
}

type dependencyObject struct {
	Metadata struct {
		Generation int64             `json:"generation"`
		Labels     map[string]string `json:"labels"`
		Name       string            `json:"name"`
		Namespace  string            `json:"namespace"`
		UID        string            `json:"uid"`
	} `json:"metadata"`
	Spec struct {
		Type      string                `json:"type"`
		DependsOn []dependencyReference `json:"dependsOn"`
		SourceRef dependencyReference   `json:"sourceRef"`
		ChartRef  dependencyReference   `json:"chartRef"`
		Chart     struct {
			Spec struct {
				SourceRef dependencyReference `json:"sourceRef"`
			} `json:"spec"`
		} `json:"chart"`
		ValuesFrom []dependencyReference `json:"valuesFrom"`
		PostBuild  struct {
			SubstituteFrom []dependencyReference `json:"substituteFrom"`
		} `json:"postBuild"`
		Decryption struct {
			SecretRef dependencyReference `json:"secretRef"`
		} `json:"decryption"`
		SecretRef     dependencyReference `json:"secretRef"`
		CertSecretRef dependencyReference `json:"certSecretRef"`
		Verify        struct {
			SecretRef dependencyReference `json:"secretRef"`
		} `json:"verify"`
	} `json:"spec"`
	Status struct {
		ObservedGeneration int64 `json:"observedGeneration"`
		Conditions         []struct {
			Type   string `json:"type"`
			Status string `json:"status"`
		} `json:"conditions"`
	} `json:"status"`
}

func dependsOnReferences(ref resource.Reference, items []dependencyReference) ([]resource.Reference, error) {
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
	var object dependencyObject
	if err := json.Unmarshal(raw, &object); err != nil {
		return nil, fmt.Errorf("Unable to parse dependency %s: %w", ref, err)
	}

	collector := dependencyCollector{ref: ref}
	if err := collector.collect(object); err != nil {
		return nil, err
	}
	return collector.dependencies, nil
}

type dependencyCollector struct {
	ref          resource.Reference
	dependencies []resource.Reference
}

func (c *dependencyCollector) collect(object dependencyObject) error {
	switch c.ref.Type {
	case resource.TypeKustomization:
		return c.collectKustomization(object)
	case resource.TypeHelmRelease:
		return c.collectHelmRelease(object)
	case resource.TypeGitRepository, resource.TypeOCIRepository, resource.TypeHelmRepository, resource.TypeBucket:
		return c.collectSourceSecrets(object)
	case resource.TypeHelmChart:
		return c.addKind(object.Spec.SourceRef)
	default:
		return fmt.Errorf("Unsupported dependency type %s", c.ref.Type)
	}
}

func (c *dependencyCollector) collectKustomization(object dependencyObject) error {
	if err := c.addDependsOn(object.Spec.DependsOn); err != nil {
		return err
	}
	if err := c.addKind(object.Spec.SourceRef); err != nil {
		return err
	}
	if err := c.addRequiredReferences(object.Spec.PostBuild.SubstituteFrom); err != nil {
		return err
	}
	return c.addSecret(object.Spec.Decryption.SecretRef)
}

func (c *dependencyCollector) collectHelmRelease(object dependencyObject) error {
	if err := c.addDependsOn(object.Spec.DependsOn); err != nil {
		return err
	}
	source := object.Spec.ChartRef
	if source.Name == "" {
		source = object.Spec.Chart.Spec.SourceRef
	}
	if err := c.addKind(source); err != nil {
		return err
	}
	return c.addRequiredReferences(object.Spec.ValuesFrom)
}

func (c *dependencyCollector) collectSourceSecrets(object dependencyObject) error {
	for _, secret := range []dependencyReference{
		object.Spec.SecretRef, object.Spec.CertSecretRef, object.Spec.Verify.SecretRef,
	} {
		if err := c.addSecret(secret); err != nil {
			return err
		}
	}
	return nil
}

func (c *dependencyCollector) addDependsOn(items []dependencyReference) error {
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

func (c *dependencyCollector) addRequiredReferences(items []dependencyReference) error {
	for _, item := range items {
		if item.Optional {
			continue
		}
		if err := c.addKind(item); err != nil {
			return err
		}
	}
	return nil
}

func (c *dependencyCollector) addSecret(item dependencyReference) error {
	if item.Name == "" {
		return nil
	}
	return c.add(resource.TypeSecret, item)
}

func (c *dependencyCollector) addKind(item dependencyReference) error {
	var kind resource.Type
	switch item.Kind {
	case resource.KindGitRepository:
		kind = resource.TypeGitRepository
	case resource.KindOCIRepository:
		kind = resource.TypeOCIRepository
	case resource.KindHelmRepository:
		kind = resource.TypeHelmRepository
	case resource.KindHelmChart:
		kind = resource.TypeHelmChart
	case resource.KindBucket:
		kind = resource.TypeBucket
	case resource.KindSecret:
		kind = resource.TypeSecret
	case resource.KindConfigMap:
		kind = resource.TypeConfigMap
	default:
		return fmt.Errorf("Unsupported dependency kind %q referenced by %s", item.Kind, c.ref)
	}
	return c.add(kind, item)
}

func (c *dependencyCollector) add(kind resource.Type, item dependencyReference) error {
	if item.Name == "" {
		return fmt.Errorf("Dependency of %s has no name", c.ref)
	}
	namespace := item.Namespace
	if namespace == "" {
		namespace = c.ref.Namespace
	}
	dependency := resource.NewReference(namespace, item.Name, kind)
	if !slices.Contains(c.dependencies, dependency) {
		c.dependencies = append(c.dependencies, dependency)
	}
	return nil
}
