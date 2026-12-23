package flux

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/nguiland/cluster-toolkit/internal/flux/dependencies"
	"github.com/nguiland/cluster-toolkit/internal/flux/reconcile"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type resourceSuspension struct {
	Metadata metav1.ObjectMeta `json:"metadata"`
	Spec     struct {
		Suspend bool `json:"suspend"`
	} `json:"spec"`
}

// DependentSuspension tracks the plan and suspension state observed by SuspendDependents.
type DependentSuspension struct {
	Plan                dependencies.DependentPlan
	suspended           map[resource.Reference]string
	previouslySuspended map[resource.Reference]bool
}

// SuspendDependents suspends dependents after their own dependents. Once a plan
// is created, it returns partial state on error so changed resources can be resumed.
func (c Client) SuspendDependents(
	ctx context.Context,
	target resource.Reference,
	namespaces ...string,
) (DependentSuspension, error) {
	plan, err := (dependencies.Coordinator{Runner: c.Runner}).Dependents(ctx, target, namespaces...)
	if err != nil {
		return DependentSuspension{}, err
	}
	state := DependentSuspension{
		Plan:                plan,
		suspended:           make(map[resource.Reference]string),
		previouslySuspended: make(map[resource.Reference]bool),
	}
	for _, ref := range slices.Backward(plan.Ordered()) {
		uid, err := c.Suspend(ctx, ref)
		if err != nil {
			return state, err
		}
		if uid == "" {
			state.previouslySuspended[ref] = true
		} else {
			state.suspended[ref] = uid
		}
	}
	return state, nil
}

// PreviouslySuspended reports whether a resource was already suspended when inspected.
func (s DependentSuspension) PreviouslySuspended(ref resource.Reference) bool {
	return s.previouslySuspended[ref]
}

// ResumeDependents resumes tracked resources in the supplied order, skipping
// untracked resources and stopping on error. Successfully resumed and reconciled
// resources are removed from the state.
func (c Client) ResumeDependents(ctx context.Context, state *DependentSuspension, refs []resource.Reference) error {
	for _, ref := range refs {
		uid, ok := state.suspended[ref]
		if !ok {
			continue
		}
		if err := c.Resume(ctx, ref, uid); err != nil {
			return err
		}
		delete(state.suspended, ref)
	}
	return nil
}

// Suspend supports HelmReleases and Kustomizations. It returns the UID only when
// this call suspends the resource.
func (c Client) Suspend(ctx context.Context, ref resource.Reference) (string, error) {
	current, err := c.readSuspension(ctx, ref)
	if err != nil {
		return "", err
	}
	if current.Spec.Suspend {
		return "", nil
	}
	if err := c.patchSuspension(ctx, ref, current, true); err != nil {
		return "", err
	}
	return string(current.Metadata.UID), nil
}

// Resume supports HelmReleases and Kustomizations. It checks the supplied UID,
// removes suspension if present, and requests reconciliation.
func (c Client) Resume(ctx context.Context, ref resource.Reference, uid string) error {
	current, err := c.readSuspension(ctx, ref)
	if err != nil {
		return err
	}
	if uid == "" || string(current.Metadata.UID) != uid {
		return fmt.Errorf("Cannot restore suspension of %s: resource identity changed", ref)
	}
	if current.Spec.Suspend {
		if err := c.patchSuspension(ctx, ref, current, false); err != nil {
			return err
		}
	}
	return (reconcile.Reconciler{Runner: c.Runner}).Reconcile(ctx, ref)
}

func (c Client) readSuspension(ctx context.Context, ref resource.Reference) (resourceSuspension, error) {
	if err := dependencies.ValidateDependentKind(ref.Kind); err != nil {
		return resourceSuspension{}, fmt.Errorf("Cannot change suspension of %s: %w", ref, err)
	}
	if ref.Name == "" || ref.Namespace == "" {
		return resourceSuspension{}, fmt.Errorf("A namespaced %s is required, got %s", ref.Kind, ref)
	}
	raw, err := kubectl.Get(ctx, c.Runner, ref.Kind, ref.Name,
		kubectl.OptionNamespace, ref.Namespace, kubectl.OptionOutput, kubectl.OutputJSON)
	if err != nil {
		return resourceSuspension{}, fmt.Errorf("Unable to read suspension of %s: %w", ref, err)
	}
	var current resourceSuspension
	if err := json.Unmarshal([]byte(raw), &current); err != nil {
		return resourceSuspension{}, fmt.Errorf("Unable to parse suspension of %s: %w", ref, err)
	}
	if current.Metadata.UID == "" || current.Metadata.ResourceVersion == "" {
		return resourceSuspension{}, fmt.Errorf("Missing identity or resource version for %s", ref)
	}
	return current, nil
}

func (c Client) patchSuspension(ctx context.Context, ref resource.Reference, current resourceSuspension, suspend bool) error {
	patch, err := json.Marshal([]struct {
		Op    string `json:"op"`
		Path  string `json:"path"`
		Value any    `json:"value"`
	}{
		{Op: "test", Path: "/metadata/uid", Value: current.Metadata.UID},
		{Op: "test", Path: "/metadata/resourceVersion", Value: current.Metadata.ResourceVersion},
		{Op: "add", Path: "/spec/suspend", Value: suspend},
	})
	if err != nil {
		return fmt.Errorf("Unable to build suspension patch for %s: %w", ref, err)
	}
	if err := kubectl.PatchQuietStdout(ctx, c.Runner, ref.Kind, ref.Name,
		kubectl.OptionNamespace, ref.Namespace, "--type", "json", "-p", string(patch)); err != nil {
		return fmt.Errorf("Unable to change suspension of %s: %w", ref, err)
	}
	return nil
}
