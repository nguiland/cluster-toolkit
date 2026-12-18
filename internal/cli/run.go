package cli

import (
	"context"

	"github.com/nguiland/cluster-toolkit/internal/config"
	"github.com/nguiland/cluster-toolkit/internal/execx"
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

	runner := execx.Runner{}
	portForward := newPortForwardHandler(runner)

	monitor := waiter.NewMonitor(cfg.WaitResourceAnimate)
	defer monitor.Close()

	ctx = waiter.WithMonitor(ctx, monitor)

	handlers := map[string]commandFunc{
		"deploy":        bindRunner(deployEnvironment, runner),
		"pipeline":      bindRunner(executePipeline, runner),
		"setup":         bindRunner(setupCluster, runner),
		"port-forward":  portForward.run,
		"install":       bindRunner(installService, runner),
		"teardown":      bindRunner(teardownEnvironment, runner),
		"reset-kubeadm": bindRunner(resetKubeadm, runner),
		"version":       bindRunner(showVersion, runner),
	}

	handler, ok := handlers[args[0]]
	if !ok {
		return usage()
	}

	return handler(ctx, cfg, args[1:])
}
