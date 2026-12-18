package deploy

import (
	"context"

	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/providerfactory"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func (a App) prepareEnvironment(ctx context.Context, environment, namespace string) error {
	ref := resource.NewReference(infra.NamespaceFluxSystem, infra.KustomizationNamespace, resource.TypeKustomization)
	if err := a.Flux.Wait(ctx, ref, deploymentWaitTimeout); err != nil {
		return err
	}

	if err := a.configureProvider(ctx, environment); err != nil {
		return err
	}

	ref = resource.NewReference(namespace, infra.KustomizationCommon, resource.TypeKustomization)
	if err := a.Flux.Ensure(ctx, ref, deploymentWaitTimeout, false); err != nil {
		return err
	}

	ref = resource.NewReference(namespace, infra.KustomizationPlatformCertificates, resource.TypeKustomization)
	if err := a.Flux.Ensure(ctx, ref, deploymentWaitTimeout, true); err != nil {
		return err
	}

	ref = resource.NewReference(namespace, infra.HelmReleaseIngressIPDiscoverer, resource.TypeHelmRelease)
	return a.Flux.Ensure(ctx, ref, deploymentWaitTimeout, true)
}

func (a App) configureProvider(ctx context.Context, environment string) error {
	localProvider, ok, err := providerfactory.Resolve(a.cfg, environment, a.Runner)
	if err != nil || !ok {
		return err
	}

	return localProvider.Configure(ctx)
}

func (a App) configureRegistryAuth(ctx context.Context, environment string) error {
	localProvider, ok, err := providerfactory.Resolve(a.cfg, environment, a.Runner)
	if err != nil || !ok {
		return err
	}

	return localProvider.ConfigureRegistryAuth(ctx)
}
