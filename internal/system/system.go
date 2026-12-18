package system

import (
	"context"

	"github.com/nguiland/cluster-toolkit/internal/config"
	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/providerfactory"
	"github.com/nguiland/cluster-toolkit/internal/resource"
	"github.com/nguiland/cluster-toolkit/internal/waiter"
)

func Run(ctx context.Context, cfg config.Config, runner execx.Runner, cluster, branch string) error {
	key, err := readAgeKey(cfg.SopsAgeKeyFile)
	if err != nil {
		return err
	}

	if !confirmAgeKey(cfg.SopsAgeKeyFile) {
		return errInstallationCancelled
	}

	localProvider, ok, err := providerfactory.Resolve(cfg, cluster, runner)
	if err != nil {
		return err
	}
	if ok {
		if err := localProvider.Configure(ctx); err != nil {
			return err
		}
	}

	if err := bootstrapFlux(ctx, runner, cluster, branch); err != nil {
		return err
	}

	if err := installAgeKey(ctx, runner, key); err != nil {
		return err
	}

	ref := resource.NewReference(
		infra.NamespaceFluxSystem,
		infra.KustomizationNamespace,
		resource.TypeKustomization,
	)

	return (waiter.ResourceWaiter{Runner: runner}).Wait(
		ctx,
		ref,
		resource.ConditionReady,
		"15m",
	)
}
