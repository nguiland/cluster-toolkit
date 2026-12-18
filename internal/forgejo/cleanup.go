package forgejo

import (
	"context"
	"encoding/json"

	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func (c Client) Cleanup(ctx context.Context, bootstrapNamespace string) {
	raw, err := kubectl.Get(
		ctx,
		c.Runner,
		string(resource.TypeSecret),
		infra.SecretForgejoDockerConfig,
		kubectl.OptionNamespace,
		bootstrapNamespace,
		kubectl.OptionOutput,
		kubectl.OutputJSON,
	)
	if err != nil {
		return
	}

	var secret struct {
		Metadata struct {
			OwnerReferences []struct {
				Kind       resource.Kind
				Name       string
				Controller *bool
			} `json:"ownerReferences"`
			Annotations map[string]string `json:"annotations"`
		} `json:"metadata"`
	}

	if json.Unmarshal([]byte(raw), &secret) != nil {
		return
	}

	managed := false

	for _, owner := range secret.Metadata.OwnerReferences {
		if owner.Kind == resource.KindForgejoRegistryCredentials &&
			owner.Name == infra.ResourceRegistryCredentials &&
			owner.Controller != nil &&
			*owner.Controller {
			managed = true
		}
	}

	if !managed &&
		secret.Metadata.Annotations[infra.AnnotationBootstrapNamespace] == bootstrapNamespace {
		_ = kubectl.DeleteQuietStdout(
			ctx,
			c.Runner,
			string(resource.TypeSecret),
			infra.SecretForgejoDockerConfig,
			kubectl.OptionNamespace,
			bootstrapNamespace,
			kubectl.OptionIgnoreNotFound,
		)

		logx.Warn("Removed temporary Forgejo bootstrap Docker credentials")
	}
}
