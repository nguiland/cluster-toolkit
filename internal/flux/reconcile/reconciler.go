package reconcile

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/fluxcd/pkg/apis/meta"
	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/flux/object"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
	"github.com/nguiland/cluster-toolkit/internal/waiter"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

var reconcileRequestSequence atomic.Uint64

type Reconciler struct {
	Runner execx.Runner
	Poll   time.Duration
}

func (c Reconciler) Reconcile(ctx context.Context, ref resource.Reference) error {
	_, err := c.reconcile(ctx, ref)
	return err
}

func (c Reconciler) reconcile(ctx context.Context, ref resource.Reference) (string, error) {
	stamp := fmt.Sprintf("%d-%d", time.Now().UnixNano(), reconcileRequestSequence.Add(1))

	logx.Info(
		"Requesting reconciliation of " + ref.Kind.Lower() + "/" +
			ref.Name + " in namespace " + ref.Namespace,
	)

	err := kubectl.AnnotateQuietStdout(
		ctx,
		c.Runner,
		ref.Kind,
		ref.Name,
		kubectl.OptionNamespace,
		ref.Namespace,
		meta.ReconcileRequestAnnotation+"="+stamp,
		"--overwrite",
	)
	if err != nil {
		return "", fmt.Errorf("Unable to request reconciliation of %s: %w", ref, err)
	}
	return stamp, nil
}

// ReconcileAndWait waits for Flux to handle this request and report current readiness.
func (c Reconciler) ReconcileAndWait(ctx context.Context, ref resource.Reference, timeout string) error {
	stamp, err := c.reconcile(ctx, ref)
	if err != nil {
		return err
	}
	return c.wait(ctx, ref, stamp, timeout)
}

func (c Reconciler) wait(ctx context.Context, ref resource.Reference, stamp, timeout string) error {
	return waiter.PollCondition(
		ctx, ref.String(),
		fmt.Sprintf(waiter.FormatWaitMessage, ref.Kind.Lower(), ref.Name, resource.DescriptionToBeReady, ref.Namespace),
		fmt.Sprintf(waiter.FormatWaitDetail, resource.DescriptionToBeReady, ref.Namespace),
		timeout, c.Poll,
		func(ctx context.Context) (bool, error) {
			return c.check(ctx, ref, stamp)
		},
	)
}

func (c Reconciler) check(ctx context.Context, ref resource.Reference, stamp string) (bool, error) {
	raw, found, err := object.Read(ctx, c.Runner, ref)
	if err != nil {
		return false, fmt.Errorf("Unable to check reconciliation of %s: %w", ref, err)
	}
	if !found {
		return false, fmt.Errorf("Resource %s disappeared while waiting for reconciliation", ref)
	}
	var state struct {
		Metadata metav1.ObjectMeta `json:"metadata"`
		Status   struct {
			LastHandledReconcileAt string             `json:"lastHandledReconcileAt"`
			Conditions             []metav1.Condition `json:"conditions"`
		} `json:"status"`
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		return false, fmt.Errorf("Unable to parse reconciliation status of %s: %w", ref, err)
	}
	if state.Status.LastHandledReconcileAt != stamp {
		if state.Metadata.Annotations[meta.ReconcileRequestAnnotation] != stamp {
			return false, fmt.Errorf("Reconciliation request for %s changed or was removed; retry reconciliation", ref)
		}
		return false, nil
	}
	for _, condition := range state.Status.Conditions {
		if condition.Type == "Ready" && (condition.Reason == "ArtifactFailed" || condition.Reason == "ChartPullFailed") {
			return false, fmt.Errorf("Reconciliation of %s failed: %s", ref, condition.Reason)
		}
	}
	return object.Ready(ref, raw)
}
