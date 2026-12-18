package forgejo

import (
	"context"
	"fmt"

	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

type Client struct {
	Runner execx.Runner
}

func (c Client) value(ctx context.Context, namespace, key string) (string, error) {
	return kubectl.Get(
		ctx,
		c.Runner,
		string(resource.TypeConfigMap),
		infra.ConfigMapEnvSettings,
		kubectl.OptionNamespace,
		namespace,
		kubectl.OptionOutput,
		"jsonpath={.data."+key+"}",
	)
}

func (c Client) APIURL(ctx context.Context, namespace string) (string, error) {
	scheme, err := c.value(ctx, namespace, forgejoSchemeKey)
	if err != nil {
		return "", err
	}

	host, err := c.value(ctx, namespace, forgejoHostKey)
	if err != nil {
		return "", err
	}

	if scheme == "" || host == "" {
		return "", fmt.Errorf("FORGEJO_SCHEME and FORGEJO_HOST must be set in %s/env-settings", namespace)
	}

	return scheme + "://" + host, nil
}

func (c Client) RegistryHost(ctx context.Context, namespace string) (string, error) {
	host, err := c.value(ctx, namespace, imageRegistryHostKey)
	if err != nil {
		return "", err
	}

	port, err := c.value(ctx, namespace, imageRegistryPortKey)
	if err != nil {
		return "", err
	}

	if host == "" || port == "" {
		return "", fmt.Errorf("IMAGE_REGISTRY_HOST and IMAGE_REGISTRY_PORT must be set")
	}

	return host + ":" + port, nil
}
