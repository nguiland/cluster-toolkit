package flux

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/fluxcd/pkg/apis/meta"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
	"github.com/nguiland/cluster-toolkit/internal/waiter"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

var reconcileRequestSequence atomic.Uint64

func (c Client) Reconcile(ctx context.Context, ref resource.Reference) error {
	_, err := c.reconcile(ctx, ref)
	return err
}

func (c Client) reconcile(ctx context.Context, ref resource.Reference) (string, error) {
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
func (c Client) ReconcileAndWait(ctx context.Context, ref resource.Reference, timeout string) error {
	stamp, err := c.reconcile(ctx, ref)
	if err != nil {
		return err
	}
	return c.waitReconciliation(ctx, ref, stamp, timeout)
}

func (c Client) waitReconciliation(ctx context.Context, ref resource.Reference, stamp, timeout string) error {
	return waiter.PollCondition(
		ctx, ref.String(),
		fmt.Sprintf(waiter.FormatWaitMessage, ref.Kind.Lower(), ref.Name, resource.DescriptionToBeReady, ref.Namespace),
		fmt.Sprintf(waiter.FormatWaitDetail, resource.DescriptionToBeReady, ref.Namespace),
		timeout, c.Waiter.Poll,
		func(ctx context.Context) (bool, error) {
			return c.checkReconciliation(ctx, ref, stamp)
		},
	)
}

func (c Client) checkReconciliation(ctx context.Context, ref resource.Reference, stamp string) (bool, error) {
	raw, found, err := c.readDependency(ctx, ref)
	if err != nil {
		return false, fmt.Errorf("Unable to check reconciliation of %s: %w", ref, err)
	}
	if !found {
		return false, fmt.Errorf("Resource %s disappeared while waiting for reconciliation", ref)
	}
	var object struct {
		Metadata metav1.ObjectMeta `json:"metadata"`
		Status   struct {
			LastHandledReconcileAt string             `json:"lastHandledReconcileAt"`
			Conditions             []metav1.Condition `json:"conditions"`
		} `json:"status"`
	}
	if err := json.Unmarshal(raw, &object); err != nil {
		return false, fmt.Errorf("Unable to parse reconciliation status of %s: %w", ref, err)
	}
	if object.Status.LastHandledReconcileAt != stamp {
		if object.Metadata.Annotations[meta.ReconcileRequestAnnotation] != stamp {
			return false, fmt.Errorf("Reconciliation request for %s changed or was removed; retry reconciliation", ref)
		}
		return false, nil
	}
	for _, condition := range object.Status.Conditions {
		if condition.Type == "Ready" && (condition.Reason == "ArtifactFailed" || condition.Reason == "ChartPullFailed") {
			return false, fmt.Errorf("Reconciliation of %s failed: %s", ref, condition.Reason)
		}
	}
	return dependencyReady(ref, raw)
}
