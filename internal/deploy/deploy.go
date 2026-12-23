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
	environment = strings.TrimSpace(environment)
	if environment == "" {
		return fmt.Errorf("An environment is required")
	}

	namespace = strings.TrimSpace(namespace)
	if namespace == "" {
		return fmt.Errorf("A namespace is required")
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

	forgejo := resource.NewReference(state.bootstrapNamespace, infra.HelmReleaseForgejo, resource.KindHelmRelease)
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

	if err := o.prepareForgejoDependents(ctx, &state); err != nil {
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
