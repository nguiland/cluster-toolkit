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

func (c Client) Wait(ctx context.Context, key types.NamespacedName) error {
	return c.WaitTask(ctx, key, "")
}

func (c Client) WaitTask(
	ctx context.Context,
	key types.NamespacedName,
	taskName string,
) error {
	w := waiter.ResourceWaiter{
		Runner:   c.Runner,
		Poll:     intervalPipelinePoll,
		TaskName: taskName,
	}

	ref := resource.NewReference(key.Namespace, key.Name, resource.KindPipelineRun)

	err := w.Wait(
		ctx,
		ref,
		resource.ConditionSucceeded,
		timeoutPipelineRunWait,
	)

	if err != nil {
		c.logFailureDetails(key)

		return fmt.Errorf("%s %s failed or timed out: %w", resource.KindPipelineRun, key.Name, err)
	}

	logx.Info(fmt.Sprintf("%s %s succeeded", resource.KindPipelineRun, key.Name))

	return nil
}

func (c Client) logFailureDetails(key types.NamespacedName) {
	details, err := kubectl.Describe(
		context.Background(),
		c.Runner,
		resource.KindPipelineRun,
		key.Name,
		kubectl.OptionNamespace,
		key.Namespace,
	)
	if err == nil {
		logx.Error(details)
	}
}
