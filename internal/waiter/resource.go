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
		return fmt.Errorf("Timed out waiting for %s/%s", ref.Type, ref.Name)
	}

	return err
}

type resourceStatus struct {
	Status struct {
		Conditions []struct {
			Type   string
			Status string
			Reason string
		} `json:"conditions"`

		ContainerStatuses []struct {
			State struct {
				Waiting struct {
					Reason string `json:"reason"`
				} `json:"waiting"`
			} `json:"state"`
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
			string(ref.Type),
			ref.Name,
			kubectl.OptionNamespace,
			ref.Namespace,
		)
		return err == nil, nil
	}

	status, ok := w.getStatus(ctx, ref)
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
) (resourceStatus, bool) {
	raw, err := kubectl.Get(
		ctx,
		w.Runner,
		string(ref.Type),
		ref.Name,
		kubectl.OptionNamespace,
		ref.Namespace,
		kubectl.OptionOutput,
		kubectl.OutputJSON,
	)
	if err != nil {
		return resourceStatus{}, false
	}

	var status resourceStatus
	if err := json.Unmarshal([]byte(raw), &status); err != nil {
		return resourceStatus{}, false
	}

	return status, true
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
			case "True":
				return true, nil
			case "False":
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
			c.Status == "True" {
			return true, nil
		}
	}

	return false, nil
}

func checkContainerStatuses(status resourceStatus) (bool, error) {
	for _, s := range status.Status.ContainerStatuses {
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
