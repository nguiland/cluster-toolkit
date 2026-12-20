package cli

import (
	"context"

	"github.com/nguiland/cluster-toolkit/internal/command"
	"github.com/nguiland/cluster-toolkit/internal/config"
	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/tooling"
	"github.com/nguiland/cluster-toolkit/internal/waiter"
)

type commandHandler func(context.Context, config.Config, []string, execx.Runner) error

type commandFunc func(context.Context, config.Config, []string) error

func bindRunner(handler commandHandler, runner execx.Runner) commandFunc {
	return func(ctx context.Context, cfg config.Config, args []string) error {
		return handler(ctx, cfg, args, runner)
	}
}

func Run(ctx context.Context, cfg config.Config, args []string) error {
	if len(args) == 0 {
		return usage()
	}

	runner, err := prepareRunner(ctx, args[0])
	if err != nil {
		return err
	}
	portForward := newPortForwardHandler(runner)

	monitor := waiter.NewMonitor(cfg.WaitResourceAnimate)
	defer monitor.Close()

	ctx = waiter.WithMonitor(ctx, monitor)

	handlers := map[string]commandFunc{
		command.Deploy:       bindRunner(deployEnvironment, runner),
		command.Pipeline:     bindRunner(executePipeline, runner),
		command.Setup:        bindRunner(setupCluster, runner),
		command.PortForward:  portForward.run,
		command.Install:      bindRunner(installService, runner),
		command.Teardown:     bindRunner(teardownEnvironment, runner),
		command.ResetKubeadm: bindRunner(resetKubeadm, runner),
		command.Version:      bindRunner(showVersion, runner),
	}

	handler, ok := handlers[args[0]]
	if !ok {
		return usage()
	}

	return handler(ctx, cfg, args[1:])
}

func prepareRunner(ctx context.Context, commandName string) (execx.Runner, error) {
	switch commandName {
	case command.Deploy, command.Setup, command.Pipeline, command.PortForward, command.Teardown, command.ResetKubeadm:
		needFlux := commandName == command.Setup || commandName == command.Teardown
		checkCluster := commandName != command.ResetKubeadm
		tools, err := tooling.Prepare(ctx, needFlux, checkCluster)
		if err != nil {
			return execx.Runner{}, err
		}
		return execx.Runner{Kubectl: tools.Kubectl, Flux: tools.Flux}, nil
	default:
		return execx.Runner{}, nil
	}
}
