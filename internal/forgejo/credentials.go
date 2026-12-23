package forgejo

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"

	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/resource"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func (c Client) EnsureBootstrapCredentials(ctx context.Context, namespace, bootstrapNamespace string) error {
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

	if err == nil {
		var secret metav1.PartialObjectMetadata

		if err := json.Unmarshal([]byte(raw), &secret); err != nil {
			return fmt.Errorf("Unable to parse bootstrap registry credentials metadata: %w", err)
		}

		for _, owner := range secret.OwnerReferences {
			if owner.Kind == string(resource.KindForgejoRegistryCredentials) &&
				owner.Name == infra.ResourceRegistryCredentials &&
				owner.Controller != nil &&
				*owner.Controller {
				return nil
			}
		}

		if secret.Annotations[infra.AnnotationBootstrapNamespace] != bootstrapNamespace {
			return fmt.Errorf(
				"%s %s/%s is neither controller-managed nor bootstrap-marked",
				resource.KindSecret,
				bootstrapNamespace,
				infra.SecretForgejoDockerConfig,
			)
		}
	}

	host, err := c.RegistryHost(ctx, namespace)
	if err != nil {
		return err
	}

	username, password, err := c.adminCredentials(ctx, bootstrapNamespace)
	if err != nil {
		return err
	}

	auth := base64.StdEncoding.EncodeToString([]byte(username + ":" + password))

	docker := map[string]any{
		"auths": map[string]any{
			host: map[string]string{
				"auth": auth,
			},
		},
	}

	encoded, _ := json.Marshal(docker)

	manifest := corev1.Secret{
		APIVersion: "v1",
		Kind:       string(resource.KindSecret),
		Name:       infra.SecretForgejoDockerConfig,
		Namespace:  bootstrapNamespace,
		Annotations: map[string]string{
			infra.AnnotationBootstrapNamespace: bootstrapNamespace,
		},
		Type: corev1.SecretTypeDockerConfigJson,
		Data: map[string][]byte{
			corev1.DockerConfigJsonKey: encoded,
		},
	}

	data, err := json.Marshal(manifest)
	if err != nil {
		return err
	}

	return kubectl.ApplyQuietStdout(
		ctx,
		c.Runner,
		data,
		kubectl.OptionFilename,
		"-",
	)
}
