package deploy

import (
	"context"

	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/providerfactory"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func (o Orchestrator) prepareEnvironment(ctx context.Context, environment, namespace string) error {
	if err := o.configureProvider(ctx, environment); err != nil {
		return err
	}

	ref := resource.NewReference(infra.NamespaceFluxSystem, infra.KustomizationNamespace, resource.TypeKustomization)
	if err := o.Flux.Wait(ctx, ref, deploymentWaitTimeout); err != nil {
		return err
	}

	ref = resource.NewReference(namespace, infra.KustomizationCommon, resource.TypeKustomization)
	return o.Flux.Ensure(ctx, ref, deploymentWaitTimeout, false)
}

func (o Orchestrator) configureProvider(ctx context.Context, environment string) error {
	localProvider, ok, err := providerfactory.Resolve(o.cfg, environment, o.Runner)
	if err != nil || !ok {
		return err
	}

	return localProvider.Configure(ctx)
}

func (o Orchestrator) configureRegistryAuth(ctx context.Context, environment string) error {
	localProvider, ok, err := providerfactory.Resolve(o.cfg, environment, o.Runner)
	if err != nil || !ok {
		return err
	}

	return localProvider.ConfigureRegistryAuth(ctx)
}
