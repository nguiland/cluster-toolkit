package flux

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

type resourceSuspension struct {
	Metadata struct {
		UID             string `json:"uid"`
		ResourceVersion string `json:"resourceVersion"`
	} `json:"metadata"`
	Spec struct {
		Suspend bool `json:"suspend"`
	} `json:"spec"`
}

// DependentSuspension tracks the plan and resources changed by SuspendDependents.
type DependentSuspension struct {
	Plan                DependentPlan
	suspended           map[resource.Reference]string
	previouslySuspended map[resource.Reference]bool
}

// SuspendDependents returns the partial state even on error so changed resources
// can be resumed. Dependents are suspended after their own dependents.
func (c Client) SuspendDependents(
	ctx context.Context,
	target resource.Reference,
	namespaces ...string,
) (DependentSuspension, error) {
	plan, err := c.Dependents(ctx, target, namespaces...)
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

// PreviouslySuspended reports whether the resource was suspended before this operation.
func (s DependentSuspension) PreviouslySuspended(ref resource.Reference) bool {
	return s.previouslySuspended[ref]
}

// ResumeDependents resumes requested resources in the supplied order, stopping
// on error. Successfully resumed resources are removed from the state.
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
	return current.Metadata.UID, nil
}

// Resume supports HelmReleases and Kustomizations. It only resumes the same
// resource that was suspended by the caller.
func (c Client) Resume(ctx context.Context, ref resource.Reference, uid string) error {
	current, err := c.readSuspension(ctx, ref)
	if err != nil {
		return err
	}
	if uid == "" || current.Metadata.UID != uid {
		return fmt.Errorf("Cannot restore suspension of %s: resource identity changed", ref)
	}
	if current.Spec.Suspend {
		if err := c.patchSuspension(ctx, ref, current, false); err != nil {
			return err
		}
	}
	return c.Reconcile(ctx, ref)
}

func (c Client) readSuspension(ctx context.Context, ref resource.Reference) (resourceSuspension, error) {
	kind, err := dependentResourceKind(ref.Type)
	if err != nil {
		return resourceSuspension{}, fmt.Errorf("Cannot change suspension of %s: %w", ref, err)
	}
	if ref.Name == "" || ref.Namespace == "" {
		return resourceSuspension{}, fmt.Errorf("A namespaced %s is required, got %s", kind, ref)
	}
	raw, err := kubectl.Get(ctx, c.Runner, ref.Type, ref.Name,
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
	if err := kubectl.PatchQuietStdout(ctx, c.Runner, ref.Type, ref.Name,
		kubectl.OptionNamespace, ref.Namespace, "--type", "json", "-p", string(patch)); err != nil {
		return fmt.Errorf("Unable to change suspension of %s: %w", ref, err)
	}
	return nil
}
