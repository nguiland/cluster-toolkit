package flux

import (
	"context"
	"encoding/json"

	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func (c Client) Dependents(ctx context.Context, namespace, dependencyNamespace string, targets ...string) ([]string, error) {
	raw, err := kubectl.Get(
		ctx,
		c.Runner,
		string(resource.TypeHelmRelease),
		kubectl.OptionNamespace,
		namespace,
		kubectl.OptionOutput,
		kubectl.OutputJSON,
	)
	if err != nil {
		return nil, err
	}

	var doc struct {
		Items []struct {
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
			Spec struct {
				DependsOn []struct {
					Name      string
					Namespace string
				} `json:"dependsOn"`
			} `json:"spec"`
		} `json:"items"`
	}

	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return nil, err
	}

	wanted := make(map[string]bool, len(targets))
	for _, target := range targets {
		wanted[target] = true
	}

	var dependents []string

	for _, item := range doc.Items {
		for _, dependency := range item.Spec.DependsOn {
			depNamespace := dependency.Namespace
			if depNamespace == "" {
				depNamespace = namespace
			}

			if wanted[dependency.Name] && depNamespace == dependencyNamespace {
				dependents = append(dependents, item.Metadata.Name)
				break
			}
		}
	}

	return dependents, nil
}
