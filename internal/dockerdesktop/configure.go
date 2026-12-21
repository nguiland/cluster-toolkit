package dockerdesktop

import (
	"context"
	"strings"

	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/provider"
	"github.com/nguiland/cluster-toolkit/internal/resource"
	"github.com/nguiland/cluster-toolkit/internal/toolname"
	"github.com/nguiland/cluster-toolkit/internal/waiter"
)

func (d DockerDesktop) Configure(ctx context.Context) error {
	if err := d.require(ctx); err != nil {
		return err
	}

	if err := d.configureKubelet(ctx); err != nil {
		return err
	}

	if err := waiter.Track(
		ctx,
		"node/"+d.Node,
		"Waiting for node/"+d.Node+" to be ready",
		"waiting to be ready",
		func(ctx context.Context) error {
			return kubectl.WaitQuietStdout(
				ctx,
				d.Runner,
				"--for="+resource.ConditionReady,
				"node/"+d.Node,
				"--timeout="+provider.TimeoutNodeReady,
			)
		},
	); err != nil {
		return err
	}

	if err := d.configureContainerdRegistryRoute(ctx); err != nil {
		return err
	}

	logx.Info("Configured Docker Desktop kubelet and containerd registry route")
	return nil
}

func (d DockerDesktop) configureKubelet(ctx context.Context) error {
	return d.Runner.Run(
		ctx,
		toolname.Docker,
		"exec",
		d.Node,
		"sh",
		"-ec",
		scriptKubelet,
	)
}

func (d DockerDesktop) configureContainerdRegistryRoute(
	ctx context.Context,
) error {
	expectedAuth := strings.TrimRight(configContainerdHosts, "\n")

	return d.Runner.Run(
		ctx,
		toolname.Docker,
		"exec",
		d.Node,
		"sh",
		"-ec",
		scriptContainerdRoute,
		"sh",
		expectedAuth,
	)
}
