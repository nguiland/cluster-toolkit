package dockerdesktop

import (
	"context"
	"fmt"

	"github.com/nguiland/cluster-toolkit/internal/config"
	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/provider"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

type DockerDesktop struct {
	Runner execx.Runner
	Node   string
}

var _ provider.LocalClusterProvider = DockerDesktop{}

func New(cfg config.Config, runner execx.Runner) DockerDesktop {
	return DockerDesktop{
		Runner: runner,
		Node:   cfg.DockerDesktopNode,
	}
}

func (d DockerDesktop) require(ctx context.Context) error {
	if _, err := kubectl.Get(ctx, d.Runner, string(resource.TypeNode), d.Node); err != nil {
		return fmt.Errorf(
			"Docker Desktop node %q is unavailable in Kubernetes",
			d.Node,
		)
	}

	if _, err := d.Runner.Output(
		ctx,
		"docker",
		"container",
		"inspect",
		d.Node,
	); err != nil {
		return fmt.Errorf(
			"Docker Desktop node container %q is unavailable",
			d.Node,
		)
	}

	return nil
}
