package system

import (
	"context"

	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/toolname"
)

func bootstrapFlux(ctx context.Context, runner execx.Runner, cluster, branch string) error {
	return runner.Run(
		ctx,
		toolname.Flux, "bootstrap", "github",
		"--namespace="+infra.NamespaceFluxSystem,
		"--components-extra=image-reflector-controller,image-automation-controller",
		"--token-auth",
		"--owner=biya-bi",
		"--repository=nguiland-ops-flux",
		"--branch="+branch,
		"--path=clusters/"+cluster,
		"--personal",
	)
}
