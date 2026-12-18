package flux

import (
	"context"
	"strconv"
	"strings"

	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func (c Client) SetSuspended(ctx context.Context, namespace string, names []string, value bool) error {
	for _, name := range names {
		if err := c.setReleaseSuspended(ctx, namespace, name, value); err != nil {
			return err
		}
	}

	return nil
}

func (c Client) setReleaseSuspended(ctx context.Context, namespace, name string, value bool) error {
	if strings.TrimSpace(name) == "" {
		return nil
	}

	current, err := kubectl.Get(
		ctx,
		c.Runner,
		string(resource.TypeHelmRelease),
		name,
		kubectl.OptionNamespace,
		namespace,
		kubectl.OptionOutput,
		suspendFieldJSONPath,
	)
	if err != nil {
		return err
	}

	desired := strconv.FormatBool(value)

	if strings.EqualFold(current, desired) {
		return nil
	}

	patch := `{"spec":{"suspend":` + desired + `}}`

	if err := kubectl.PatchQuietStdout(
		ctx,
		c.Runner,
		string(resource.TypeHelmRelease),
		name,
		kubectl.OptionNamespace,
		namespace,
		"--type",
		mergePatchType,
		"-p",
		patch,
	); err != nil {
		return err
	}

	if !value {
		ref := resource.NewReference(namespace, name, resource.TypeHelmRelease)
		return c.Reconcile(ctx, ref)
	}

	return nil
}
