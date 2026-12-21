package deploy

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/portforward"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func (a App) Deploy(ctx context.Context, environment, namespace string) (result error) {
	if strings.TrimSpace(environment) == "" || strings.TrimSpace(namespace) == "" {
		return fmt.Errorf("Both an environment and a namespace are required")
	}
	if strings.TrimSpace(a.cfg.BootstrapNamespace) == "" {
		return fmt.Errorf("A bootstrap namespace is required")
	}

	state := deploymentState{
		namespace:          namespace,
		bootstrapNamespace: a.cfg.BootstrapNamespace,
	}

	if err := a.prepareEnvironment(ctx, environment, namespace); err != nil {
		return err
	}

	defer func() {
		result = errors.Join(result, a.cleanupDeployment(&state))
		if result == nil {
			logx.Info("Deployment completed")
		}
	}()

	forgejo := resource.NewReference(state.bootstrapNamespace, infra.HelmReleaseForgejo, resource.TypeHelmRelease)
	var err error
	state.dependents, err = a.Flux.SuspendDependents(ctx, forgejo, state.namespace, state.bootstrapNamespace)
	if err != nil {
		return err
	}

	if err := a.prepareForgejo(ctx, environment, state); err != nil {
		return err
	}

	if err := a.waitSharedDependencies(ctx, state.bootstrapNamespace); err != nil {
		return fmt.Errorf("Unable to prepare shared %s dependencies: %w", resource.KindPipelineRun, err)
	}

	if err := a.publishRegistryProvisioner(ctx, &state); err != nil {
		return err
	}

	if err := a.publishGitEventListener(ctx, &state); err != nil {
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

	return nil
}
