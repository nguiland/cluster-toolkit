package deploy

import (
	"context"

	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/provider/factory"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func (o Orchestrator) prepareEnvironment(ctx context.Context, environment, namespace string) error {
	if err := o.configureProvider(ctx, environment); err != nil {
		return err
	}

	ref := resource.NewReference(infra.NamespaceFluxSystem, infra.KustomizationNamespace, resource.KindKustomization)
	if err := o.Flux.Waiter.Wait(ctx, ref, resource.ConditionReady, timeoutDeploymentWait); err != nil {
		return err
	}

	ref = resource.NewReference(namespace, infra.KustomizationCommon, resource.KindKustomization)
	return o.Flux.Ensure(ctx, ref, timeoutDeploymentWait, false)
}

func (o Orchestrator) configureProvider(ctx context.Context, environment string) error {
	localProvider, ok, err := factory.Resolve(o.cfg, environment, o.Runner)
	if err != nil || !ok {
		return err
	}

	return localProvider.Configure(ctx)
}

func (o Orchestrator) configureRegistryAuth(ctx context.Context, environment string) error {
	localProvider, ok, err := factory.Resolve(o.cfg, environment, o.Runner)
	if err != nil || !ok {
		return err
	}

	return localProvider.ConfigureRegistryAuth(ctx)
}
