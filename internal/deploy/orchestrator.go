package deploy

import (
	"context"
	"fmt"

	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/portforward"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func (a App) Deploy(ctx context.Context, environment, namespace string) error {
	if environment == "" || namespace == "" {
		return fmt.Errorf("Both an environment and a namespace are required")
	}

	state := deploymentState{
		namespace:          namespace,
		bootstrapNamespace: a.cfg.BootstrapNamespace,
	}

	if err := a.prepareEnvironment(ctx, environment, namespace); err != nil {
		return err
	}

	defer func() {
		a.cleanupDeployment(state)
	}()

	if err := a.suspendForgejoConsumers(ctx, &state); err != nil {
		return err
	}

	if err := a.prepareForgejo(ctx, environment, state); err != nil {
		return err
	}

	if err := a.waitSharedDependencies(ctx, state.bootstrapNamespace); err != nil {
		return fmt.Errorf("Unable to prepare shared %s dependencies: %w", resource.KindPipelineRun, err)
	}

	if err := a.publishRegistryProvisioner(ctx, state); err != nil {
		return err
	}

	if err := a.publishGitEventListener(ctx, state); err != nil {
		return err
	}

	ref := resource.NewReference(namespace, infra.KustomizationCommon, resource.TypeKustomization)
	if err := a.Flux.Ensure(ctx, ref, deploymentWaitTimeout, false); err != nil {
		return err
	}

	if portforward.Enabled(a.cfg, environment) {
		if err := (portforward.Manager{Runner: a.Runner}).Detach(
			ctx,
			a.cfg,
			state.bootstrapNamespace,
			a.cfg.PortForwardHost,
		); err != nil {
			return err
		}
	}

	logx.Info("Deployment completed")
	return nil
}
