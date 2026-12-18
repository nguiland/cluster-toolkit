package pipeline

import (
	"context"
	"fmt"

	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
	"github.com/nguiland/cluster-toolkit/internal/waiter"

	"k8s.io/apimachinery/pkg/types"
)

func (r Runner) Wait(ctx context.Context, key types.NamespacedName) error {
	return r.WaitTask(ctx, key, "")
}

func (r Runner) WaitTask(
	ctx context.Context,
	key types.NamespacedName,
	taskName string,
) error {
	w := waiter.ResourceWaiter{
		Runner:   r.Cmd,
		Poll:     pipelinePollInterval,
		TaskName: taskName,
	}

	ref := resource.NewReference(key.Namespace, key.Name, resource.TypePipelineRun)

	err := w.Wait(
		ctx,
		ref,
		resource.ConditionSucceeded,
		pipelineRunWaitTimeout,
	)

	if err != nil {
		r.logFailureDetails(key)

		return fmt.Errorf("%s %s failed or timed out: %w", resource.KindPipelineRun, key.Name, err)
	}

	logx.Info(fmt.Sprintf("%s %s succeeded", resource.KindPipelineRun, key.Name))

	return nil
}

func (r Runner) logFailureDetails(key types.NamespacedName) {
	details, err := kubectl.Describe(
		context.Background(),
		r.Cmd,
		string(resource.TypePipelineRun),
		key.Name,
		kubectl.OptionNamespace,
		key.Namespace,
	)
	if err == nil {
		logx.Error(details)
	}
}
