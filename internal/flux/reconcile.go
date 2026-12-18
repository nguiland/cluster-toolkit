package flux

import (
	"context"
	"fmt"
	"time"

	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func (c Client) Reconcile(ctx context.Context, ref resource.Reference) error {
	stamp := fmt.Sprint(time.Now().Unix())

	logx.Info(
		"Starting reconciliation of " + string(ref.Type) + "/" +
			ref.Name + " in namespace " + ref.Namespace,
	)

	if ref.Type == resource.TypeHelmChart {
		return kubectl.AnnotateQuietStdout(
			ctx,
			c.Runner,
			string(ref.Type),
			ref.Name,
			kubectl.OptionNamespace,
			ref.Namespace,
			infra.AnnotationRequestedAt+"="+stamp,
			"--overwrite",
		)
	}

	patch := `{"metadata":{"annotations":{"` + infra.AnnotationToolkitRequestedAt + `":"` + stamp + `"}}}`

	return kubectl.PatchQuietStdout(
		ctx,
		c.Runner,
		string(ref.Type),
		ref.Name,
		kubectl.OptionNamespace,
		ref.Namespace,
		"--type",
		mergePatchType,
		"-p",
		patch,
	)
}
