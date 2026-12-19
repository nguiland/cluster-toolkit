package cli

import (
	"context"

	"github.com/nguiland/cluster-toolkit/internal/config"
	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/tooling"
	"github.com/nguiland/cluster-toolkit/internal/waiter"
)

type commandHandler func(context.Context, config.Config, []string, execx.Runner) error

type commandFunc func(context.Context, config.Config, []string) error

const (
	commandDeploy       = "deploy"
	commandSetup        = "setup"
	commandPipeline     = "pipeline"
	commandPortForward  = "port-forward"
	commandInstall      = "install"
	commandTeardown     = "teardown"
	commandResetKubeadm = "reset-kubeadm"
	commandVersion      = "version"
)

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
		commandDeploy:       bindRunner(deployEnvironment, runner),
		commandPipeline:     bindRunner(executePipeline, runner),
		commandSetup:        bindRunner(setupCluster, runner),
		commandPortForward:  portForward.run,
		commandInstall:      bindRunner(installService, runner),
		commandTeardown:     bindRunner(teardownEnvironment, runner),
		commandResetKubeadm: bindRunner(resetKubeadm, runner),
		commandVersion:      bindRunner(showVersion, runner),
	}

	handler, ok := handlers[args[0]]
	if !ok {
		return usage()
	}

	return handler(ctx, cfg, args[1:])
}

func prepareRunner(ctx context.Context, command string) (execx.Runner, error) {
	switch command {
	case commandDeploy, commandSetup, commandPipeline, commandPortForward, commandTeardown, commandResetKubeadm:
		needFlux := command == commandSetup || command == commandTeardown
		checkCluster := command != commandResetKubeadm
		tools, err := tooling.Prepare(ctx, needFlux, checkCluster)
		if err != nil {
			return execx.Runner{}, err
		}
		return execx.Runner{Kubectl: tools.Kubectl, Flux: tools.Flux}, nil
	default:
		return execx.Runner{}, nil
	}
}
