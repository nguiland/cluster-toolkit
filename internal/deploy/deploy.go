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

func (o Orchestrator) Deploy(ctx context.Context, environment, namespace string) (result error) {
	if strings.TrimSpace(environment) == "" || strings.TrimSpace(namespace) == "" {
		return fmt.Errorf("Both an environment and a namespace are required")
	}
	if strings.TrimSpace(o.cfg.BootstrapNamespace) == "" {
		return fmt.Errorf("A bootstrap namespace is required")
	}

	if err := o.prepareEnvironment(ctx, environment, namespace); err != nil {
		return err
	}

	state := deploymentState{
		namespace:          namespace,
		bootstrapNamespace: o.cfg.BootstrapNamespace,
	}

	defer func() {
		result = errors.Join(result, o.cleanupDeployment(&state))
		if result == nil {
			logx.Info("Deployment completed")
		}
	}()

	forgejo := resource.NewReference(state.bootstrapNamespace, infra.HelmReleaseForgejo, resource.TypeHelmRelease)
	var err error
	state.dependentSuspension, err = o.Flux.SuspendDependents(ctx, forgejo, state.namespace, state.bootstrapNamespace)
	if err != nil {
		return err
	}

	if err := o.prepareForgejo(ctx, environment, state); err != nil {
		return err
	}

	if err := o.waitSharedDependencies(ctx, state.bootstrapNamespace); err != nil {
		return fmt.Errorf("Unable to prepare shared %s dependencies: %w", resource.KindPipelineRun, err)
	}

	if err := o.publishRegistryProvisioner(ctx, &state); err != nil {
		return err
	}

	if err := o.publishGitEventListener(ctx, &state); err != nil {
		return err
	}

	ref := resource.NewReference(namespace, infra.KustomizationCommon, resource.TypeKustomization)
	if err := o.Flux.Ensure(ctx, ref, timeoutDeploymentWait, false); err != nil {
		return err
	}

	if portforward.Enabled(o.cfg, environment) {
		if err := (portforward.Manager{Runner: o.Runner}).Detach(
			ctx,
			o.cfg,
			state.bootstrapNamespace,
			o.cfg.PortForwardHost,
		); err != nil {
			return err
		}
	}

	return nil
}
