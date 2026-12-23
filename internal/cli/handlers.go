package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/nguiland/cluster-toolkit/internal/config"
	"github.com/nguiland/cluster-toolkit/internal/deploy"
	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/pipeline"
	"github.com/nguiland/cluster-toolkit/internal/system"
)

func showVersion(
	_ context.Context,
	_ config.Config,
	_ []string,
	_ execx.Runner,
) error {
	fmt.Println(version)
	return nil
}

func deployEnvironment(
	ctx context.Context,
	cfg config.Config,
	args []string,
	runner execx.Runner,
) error {
	if len(args) != 2 {
		return fmt.Errorf("Usage: nguiland deploy <environment> <namespace>")
	}

	return deploy.New(cfg, runner).Deploy(ctx, args[0], args[1])
}

func executePipeline(
	ctx context.Context,
	cfg config.Config,
	args []string,
	runner execx.Runner,
) error {
	if len(args) != 4 {
		return fmt.Errorf(
			"Usage: nguiland pipeline <namespace> <bootstrap-namespace> <manifest-relative-path> <bootstrap-organization>",
		)
	}

	return (pipeline.Client{
		Runner:         runner,
		MonitorEnabled: cfg.WaitResourceAnimate,
	}).Run(ctx, args[0], args[1], args[2], args[3])
}

func setupCluster(
	ctx context.Context,
	cfg config.Config,
	args []string,
	runner execx.Runner,
) error {
	if len(args) != 2 {
		return fmt.Errorf("Usage: nguiland setup <cluster> <branch>")
	}

	cluster := strings.TrimSpace(args[0])
	if cluster == "" {
		return fmt.Errorf("A cluster is required")
	}

	branch := strings.TrimSpace(args[1])
	if branch == "" {
		return fmt.Errorf("A branch is required")
	}

	if err := system.Run(ctx, cfg, runner, cluster, branch); err != nil {
		return err
	}

	return deploy.New(cfg, runner).Deploy(ctx, cluster, cluster)
}

func installService(
	ctx context.Context,
	cfg config.Config,
	args []string,
	_ execx.Runner,
) error {
	if len(args) > 1 {
		return fmt.Errorf("Usage: nguiland install [host]")
	}

	addr := ""
	if len(args) == 1 {
		addr = args[0]
	}

	return system.Install(ctx, cfg, addr)
}

func teardownEnvironment(
	ctx context.Context,
	_ config.Config,
	args []string,
	runner execx.Runner,
) error {
	if len(args) != 0 {
		return fmt.Errorf("Usage: nguiland teardown")
	}

	return system.Teardown(ctx, runner)
}

func resetKubeadm(
	ctx context.Context,
	_ config.Config,
	args []string,
	runner execx.Runner,
) error {
	if len(args) != 0 {
		return fmt.Errorf("Usage: nguiland reset-kubeadm")
	}

	return system.ResetKubeadm(ctx, runner)
}
