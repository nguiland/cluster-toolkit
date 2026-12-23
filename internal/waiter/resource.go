package waiter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/resource"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

var errTerminalFailure = errors.New("Terminal failure")

type ResourceWaiter struct {
	Runner   execx.Runner
	Poll     time.Duration
	TaskName string // Optional display name for the shared wait monitor.
}

func (w ResourceWaiter) Wait(
	ctx context.Context,
	ref resource.Reference,
	condition, timeout string,
) error {
	taskName := w.TaskName
	if taskName == "" {
		taskName = ref.String()
	}

	err := PollCondition(
		ctx,
		taskName,
		waitMessage(ref, condition),
		waitDetail(condition, ref.Namespace),
		timeout,
		w.Poll,
		func(ctx context.Context) (bool, error) {
			return w.check(ctx, ref, condition)
		},
	)
	if errors.Is(err, errPollTimedOut) {
		return fmt.Errorf("Timed out waiting for %s/%s", ref.Kind.Lower(), ref.Name)
	}

	return err
}

type resourceStatus struct {
	Status struct {
		Conditions []metav1.Condition `json:"conditions"`

		ContainerStatuses []struct {
			State corev1.ContainerState `json:"state"`
		} `json:"containerStatuses"`
	} `json:"status"`
}

func (w ResourceWaiter) check(
	ctx context.Context,
	ref resource.Reference,
	condition string,
) (bool, error) {
	if condition == resource.ConditionExists {
		_, err := kubectl.Get(
			ctx,
			w.Runner,
			ref.Kind,
			ref.Name,
			kubectl.OptionNamespace,
			ref.Namespace,
		)
		return err == nil, nil
	}

	status, ok, err := w.getStatus(ctx, ref)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, nil
	}

	if ok, err := checkConditions(status, condition); ok || err != nil {
		return ok, err
	}

	return checkContainerStatuses(status)
}

func (w ResourceWaiter) getStatus(
	ctx context.Context,
	ref resource.Reference,
) (resourceStatus, bool, error) {
	raw, err := kubectl.Get(
		ctx,
		w.Runner,
		ref.Kind,
		ref.Name,
		kubectl.OptionNamespace,
		ref.Namespace,
		kubectl.OptionOutput,
		kubectl.OutputJSON,
	)
	if err != nil {
		return resourceStatus{}, false, nil
	}

	var status resourceStatus
	if err := json.Unmarshal([]byte(raw), &status); err != nil {
		return resourceStatus{}, false, fmt.Errorf("Unable to parse status of %s: %w", ref, err)
	}

	return status, true, nil
}

func checkConditions(
	status resourceStatus,
	condition string,
) (bool, error) {
	for _, c := range status.Status.Conditions {
		if c.Type == conditionReady &&
			c.Reason != "" &&
			(c.Reason == reasonArtifactFailed || c.Reason == reasonChartPullFailed) {
			return false, fmt.Errorf("%w: %s", errTerminalFailure, c.Reason)
		}

		if condition == resource.ConditionSucceeded && c.Type == conditionSucceeded {
			switch c.Status {
			case metav1.ConditionTrue:
				return true, nil
			case metav1.ConditionFalse:
				return false, fmt.Errorf(
					"%w: %s condition Succeeded=False (%s)",
					errTerminalFailure,
					resource.KindPipelineRun,
					c.Reason,
				)
			}
		}

		if condition == resource.ConditionReady &&
			c.Type == conditionReady &&
			c.Status == metav1.ConditionTrue {
			return true, nil
		}
	}

	return false, nil
}

func checkContainerStatuses(status resourceStatus) (bool, error) {
	for _, s := range status.Status.ContainerStatuses {
		if s.State.Waiting == nil {
			continue
		}
		reason := s.State.Waiting.Reason
		if reason == reasonCrashLoopBackOff || reason == reasonContainerError {
			return false, fmt.Errorf(
				"%w: Workload entered %s",
				errTerminalFailure,
				reason,
			)
		}
	}

	return false, nil
}
