package forgejo

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"

	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func decode(s string) string {
	decoded, _ := base64.StdEncoding.DecodeString(s)
	return string(decoded)
}

func (c Client) EnsureBootstrapCredentials(ctx context.Context, namespace, bootstrapNamespace string) error {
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

	if err == nil {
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

		json.Unmarshal([]byte(raw), &secret)

		for _, owner := range secret.Metadata.OwnerReferences {
			if owner.Kind == resource.KindForgejoRegistryCredentials &&
				owner.Name == infra.ResourceRegistryCredentials &&
				owner.Controller != nil &&
				*owner.Controller {
				return nil
			}
		}

		if secret.Metadata.Annotations[infra.AnnotationBootstrapNamespace] != bootstrapNamespace {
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

	creds, err := kubectl.Get(
		ctx,
		c.Runner,
		string(resource.TypeSecret),
		infra.SecretForgejoAdmin,
		kubectl.OptionNamespace,
		bootstrapNamespace,
		kubectl.OptionOutput,
		kubectl.OutputJSON,
	)
	if err != nil {
		return err
	}

	var secret struct {
		Data map[string]string `json:"data"`
	}

	json.Unmarshal([]byte(creds), &secret)

	username := decode(secret.Data[forgejoAdminUsernameKey])
	password := decode(secret.Data[forgejoAdminPasswordKey])

	if username == "" || password == "" {
		return fmt.Errorf("Forgejo administrator credentials are missing")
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

	manifest := map[string]any{
		"apiVersion": "v1",
		"kind":       resource.KindSecret,
		"metadata": map[string]any{
			"name":      infra.SecretForgejoDockerConfig,
			"namespace": bootstrapNamespace,
			"annotations": map[string]string{
				infra.AnnotationBootstrapNamespace: bootstrapNamespace,
			},
		},
		"type": dockerConfigSecretType,
		"data": map[string]string{
			dockerConfigJSONKey: base64.StdEncoding.EncodeToString(encoded),
		},
	}

	data, _ := json.Marshal(manifest)

	return kubectl.ApplyQuietStdout(
		ctx,
		c.Runner,
		data,
		"-f",
		"-",
	)
}
