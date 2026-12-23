package waiter

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func TestPollCondition_CheckEventuallySucceeds_MarkTaskSucceeded(t *testing.T) {
	monitor := NewMonitor(false)
	defer monitor.Close()

	ctx := WithMonitor(context.Background(), monitor)

	attempts := 0
	taskName := fmt.Sprintf("%s/%s/%s", infra.NamespaceKubeSystem, resource.KindConfigMap.Lower(), infra.ConfigMapCoreDNS)
	err := PollCondition(
		ctx,
		taskName,
		"",
		"waiting for DNS forward rule",
		"1s",
		5*time.Millisecond,
		func(context.Context) (bool, error) {
			attempts++
			return attempts >= 2, nil
		},
	)
	if err != nil {
		t.Fatalf("PollCondition() unexpected error: %v", err)
	}
	if attempts != 2 {
		t.Fatalf("PollCondition() attempts = %d, want 2", attempts)
	}

	task := monitor.tasks[taskName]
	if task == nil || task.State != "succeeded" {
		t.Fatalf("monitor task = %+v, want succeeded", task)
	}
}

func TestTrack_CallbackReturnsError_MarkTaskFailed(t *testing.T) {
	monitor := NewMonitor(false)
	defer monitor.Close()

	ctx := WithMonitor(context.Background(), monitor)
	wantErr := errors.New("rollout failed")

	taskName := fmt.Sprintf("%s/%s/%s", infra.NamespaceKubeSystem, resource.KindDeployment.Lower(), infra.DeploymentCoreDNS)
	err := Track(
		ctx,
		taskName,
		"",
		"waiting for rollout",
		func(context.Context) error {
			return wantErr
		},
	)
	if !errors.Is(err, wantErr) {
		t.Fatalf("Track() error = %v, want %v", err, wantErr)
	}

	task := monitor.tasks[taskName]
	if task == nil || task.State != "failed" {
		t.Fatalf("monitor task = %+v, want failed", task)
	}
}

func TestPollCondition_CheckNeverSucceeds_ReturnTimeout(t *testing.T) {
	monitor := NewMonitor(false)
	defer monitor.Close()

	ctx := WithMonitor(context.Background(), monitor)

	err := PollCondition(
		ctx,
		"kube-system/timeout",
		"",
		"waiting",
		"20ms",
		5*time.Millisecond,
		func(context.Context) (bool, error) {
			return false, nil
		},
	)
	if !errors.Is(err, errPollTimedOut) {
		t.Fatalf("PollCondition() timeout error = %v, want errPollTimedOut", err)
	}
}
