package forgejo

import (
	"context"
	"encoding/json"

	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func (c Client) Cleanup(ctx context.Context, bootstrapNamespace string) {
	raw, err := kubectl.Get(
		ctx,
		c.Runner,
		resource.KindSecret,
		infra.SecretForgejoDockerConfig,
		kubectl.OptionNamespace,
		bootstrapNamespace,
		kubectl.OptionOutput,
		kubectl.OutputJSON,
	)
	if err != nil {
		return
	}

	var secret metav1.PartialObjectMetadata

	if json.Unmarshal([]byte(raw), &secret) != nil {
		return
	}

	managed := false

	for _, owner := range secret.OwnerReferences {
		if owner.Kind == string(resource.KindForgejoRegistryCredentials) &&
			owner.Name == infra.ResourceRegistryCredentials &&
			owner.Controller != nil &&
			*owner.Controller {
			managed = true
		}
	}

	if !managed &&
		secret.Annotations[infra.AnnotationBootstrapNamespace] == bootstrapNamespace {
		_ = kubectl.DeleteQuietStdout(
			ctx,
			c.Runner,
			resource.KindSecret,
			infra.SecretForgejoDockerConfig,
			kubectl.OptionNamespace,
			bootstrapNamespace,
			kubectl.OptionIgnoreNotFound,
		)

		logx.Warn("Removed temporary Forgejo bootstrap Docker credentials")
	}
}
