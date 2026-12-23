package dependencies

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/nguiland/cluster-toolkit/internal/flux/object"
	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
	"github.com/nguiland/cluster-toolkit/internal/waiter"
)

const (
	labelKustomizationName      = "kustomize.toolkit.fluxcd.io/name"
	labelKustomizationNamespace = "kustomize.toolkit.fluxcd.io/namespace"
	concurrencyDependencyWait   = 4
)

type snapshot struct {
	uid            string
	generation     int64
	ownerName      string
	ownerNamespace string
	existenceOnly  bool
}

// Wait discovers and waits for the target, its managing Kustomization,
// and their supported dependencies. The managing Kustomization is identified by
// the target's Flux labels; bootstrap is used during discovery while the target
// is missing. Secrets, ConfigMaps, and OCI HelmRepositories are checked for
// existence; other resources must be ready.
func (c Coordinator) Wait(
	ctx context.Context,
	target, bootstrap resource.Reference,
	timeout string,
) error {
	duration, err := time.ParseDuration(timeout)
	if err != nil || duration <= 0 {
		return fmt.Errorf("Invalid dependency timeout %q", timeout)
	}
	ctx, cancel := context.WithTimeout(ctx, duration)
	defer cancel()

	result, err := c.discoverGraph(ctx, target, bootstrap, timeout)
	if err != nil {
		return err
	}
	levels, err := result.graph.levels()
	if err != nil {
		return err
	}
	return c.waitAndVerify(ctx, levels, timeout, result.snapshots)
}

type discoveryResult struct {
	graph          graph
	missing        []resource.Reference
	snapshots      map[resource.Reference]snapshot
	owner          resource.Reference
	ownerCondition string
}

func (c Coordinator) discoverGraph(
	ctx context.Context,
	target, bootstrap resource.Reference,
	timeout string,
) (discoveryResult, error) {
	var result discoveryResult
	targetName := target.String()
	taskName := "dependencies/" + targetName
	var missing string
	var ownerProgress string
	err := waiter.PollCondition(
		ctx,
		taskName,
		"Discovering dependencies for "+targetName,
		"discovering Flux dependencies",
		timeout,
		c.Poll,
		func(ctx context.Context) (bool, error) {
			var complete bool
			var err error
			result, complete, err = c.discoverSnapshot(ctx, target, bootstrap)
			if err == nil {
				missing = reportMissingResources(ctx, taskName, target, result.missing, missing)
				ownerProgress = reportDiscoveryOwner(result, ownerProgress)
			}
			return complete, err
		},
	)
	if err != nil {
		return discoveryResult{}, discoveryError(target, result.missing, err)
	}
	return result, nil
}

func reportDiscoveryOwner(result discoveryResult, previous string) string {
	if len(result.missing) == 0 {
		return ""
	}
	progress := fmt.Sprintf("Discovery context %s | %s", result.owner, result.ownerCondition)
	if progress != previous {
		logx.Info(progress)
	}
	return progress
}

func reportMissingResources(
	ctx context.Context,
	taskName string,
	target resource.Reference,
	refs []resource.Reference,
	previous string,
) string {
	names := make([]string, 0, len(refs))
	for _, ref := range refs {
		names = append(names, ref.String())
	}
	sort.Strings(names)
	missing := strings.Join(names, ", ")
	if missing == previous {
		return missing
	}

	detail := "discovering Flux dependencies"
	targetDescription := fmt.Sprintf("%s/%s in namespace %s", target.Kind.Lower(), target.Name, target.Namespace)
	message := "No currently discovered resources are missing for " + targetDescription
	if missing != "" {
		detail = "waiting for missing resources: " + missing
		message = "Missing resources while discovering dependencies for " + targetDescription + ": " + missing
	}
	if monitor := waiter.MonitorFromContext(ctx); monitor != nil {
		monitor.Update(taskName, detail)
	}
	logx.Info(message)
	return missing
}

func (c Coordinator) discoverSnapshot(
	ctx context.Context,
	target, bootstrap resource.Reference,
) (discoveryResult, bool, error) {
	var result discoveryResult
	owner, err := c.targetOwner(ctx, target, bootstrap)
	if err != nil {
		return result, false, err
	}
	result.snapshots = make(map[resource.Reference]snapshot)
	result.owner = owner
	result.ownerCondition = "not found"
	read := func(ctx context.Context, ref resource.Reference) ([]byte, bool, error) {
		return c.readForDiscovery(ctx, ref, &result)
	}
	result.graph, result.missing, err = discover(ctx, []resource.Reference{owner, target}, read)
	if err != nil || len(result.missing) > 0 {
		return result, false, err
	}
	currentOwner, err := c.targetOwner(ctx, target, bootstrap)
	if err != nil {
		return result, false, err
	}
	return result, currentOwner == owner, nil
}

func (c Coordinator) readForDiscovery(
	ctx context.Context,
	ref resource.Reference,
	result *discoveryResult,
) ([]byte, bool, error) {
	raw, found, err := c.readWithSnapshot(ctx, ref, result.snapshots)
	if err != nil || !found || ref != result.owner {
		return raw, found, err
	}
	var state object.State
	if err := json.Unmarshal(raw, &state); err != nil {
		return nil, false, fmt.Errorf("Unable to parse status of %s: %w", result.owner, err)
	}
	result.ownerCondition = "Ready=Unknown (no Ready condition)"
	for _, condition := range state.Status.Conditions {
		if condition.Type != "Ready" {
			continue
		}
		result.ownerCondition = "Ready=" + string(condition.Status)
		if condition.Reason != "" {
			result.ownerCondition += " (" + condition.Reason + ")"
		}
		if condition.Message != "" {
			result.ownerCondition += ": " + strings.Join(strings.Fields(condition.Message), " ")
		}
		break
	}
	return raw, found, nil
}

func (c Coordinator) readWithSnapshot(
	ctx context.Context,
	ref resource.Reference,
	snapshots map[resource.Reference]snapshot,
) ([]byte, bool, error) {
	raw, found, err := object.Read(ctx, c.Runner, ref)
	if err != nil || !found || ref.Kind == resource.KindSecret || ref.Kind == resource.KindConfigMap {
		return raw, found, err
	}
	snapshot, err := readSnapshot(ref, raw)
	if err != nil {
		return nil, false, err
	}
	snapshots[ref] = snapshot
	return raw, true, nil
}

func discoveryError(target resource.Reference, missing []resource.Reference, err error) error {
	if len(missing) == 0 {
		return fmt.Errorf("Unable to discover dependencies for %s: %w", target, err)
	}
	var names []string
	for _, ref := range missing {
		names = append(names, ref.String())
	}
	return fmt.Errorf("Unable to discover dependencies; missing %s: %w", strings.Join(names, ", "), err)
}

func (c Coordinator) waitAndVerify(
	ctx context.Context,
	levels [][]resource.Reference,
	timeout string,
	snapshots map[resource.Reference]snapshot,
) error {
	if err := waitLevels(ctx, levels, func(ctx context.Context, ref resource.Reference) error {
		return c.wait(ctx, ref, timeout, snapshots[ref])
	}); err != nil {
		return err
	}
	return waitLevels(ctx, levels, func(ctx context.Context, ref resource.Reference) error {
		return c.verify(ctx, ref, timeout, snapshots)
	})
}

func (c Coordinator) verify(
	ctx context.Context,
	ref resource.Reference,
	timeout string,
	snapshots map[resource.Reference]snapshot,
) error {
	raw, found, err := object.Read(ctx, c.Runner, ref)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("Dependency %s disappeared; retry deployment", ref)
	}
	snapshot, tracked := snapshots[ref]
	if !tracked {
		return nil
	}
	if err := checkSnapshot(ref, raw, snapshot); err != nil {
		return err
	}
	ready, err := object.Ready(ref, raw)
	if err != nil {
		return err
	}
	if !ready {
		return c.wait(ctx, ref, timeout, snapshot)
	}
	return nil
}

func (c Coordinator) targetOwner(
	ctx context.Context,
	target, bootstrap resource.Reference,
) (resource.Reference, error) {
	raw, found, err := object.Read(ctx, c.Runner, target)
	if err != nil {
		return resource.Reference{}, fmt.Errorf("Unable to read %s: %w", target, err)
	}
	if !found {
		return bootstrap, nil
	}
	owner, found, err := managingKustomization(target, raw)
	if err != nil {
		return resource.Reference{}, err
	}
	if !found {
		return resource.Reference{}, fmt.Errorf("Cannot determine the Flux Kustomization managing %s", target)
	}
	return owner, nil
}

func (c Coordinator) wait(ctx context.Context, ref resource.Reference, timeout string, expected snapshot) error {
	description := resource.DescriptionToBeReady
	if ref.Kind == resource.KindSecret || ref.Kind == resource.KindConfigMap || expected.existenceOnly {
		description = resource.DescriptionToExist
	}
	return waiter.PollCondition(
		ctx,
		ref.String(),
		fmt.Sprintf(waiter.FormatWaitMessage, ref.Kind.Lower(), ref.Name, description, ref.Namespace),
		fmt.Sprintf(waiter.FormatWaitDetail, description, ref.Namespace),
		timeout,
		c.Poll,
		func(ctx context.Context) (bool, error) {
			raw, found, err := object.Read(ctx, c.Runner, ref)
			if err != nil {
				return false, fmt.Errorf("Unable to check %s: %w", ref, err)
			}
			if !found || ref.Kind == resource.KindSecret || ref.Kind == resource.KindConfigMap {
				return found, nil
			}
			if err := checkSnapshot(ref, raw, expected); err != nil {
				return false, err
			}
			return object.Ready(ref, raw)
		},
	)
}

func readSnapshot(ref resource.Reference, raw []byte) (snapshot, error) {
	var state object.State
	if err := json.Unmarshal(raw, &state); err != nil {
		return snapshot{}, fmt.Errorf("Unable to parse %s: %w", ref, err)
	}
	if state.Metadata.UID == "" || state.Metadata.Generation == 0 {
		return snapshot{}, fmt.Errorf("Missing identity or generation for dependency %s", ref)
	}
	result := snapshot{
		uid:           string(state.Metadata.UID),
		generation:    state.Metadata.Generation,
		existenceOnly: object.IsOCIHelmRepository(ref, state.Spec.Type),
	}
	if ref.Kind == resource.KindHelmRelease {
		result.ownerName = state.Metadata.Labels[labelKustomizationName]
		result.ownerNamespace = state.Metadata.Labels[labelKustomizationNamespace]
	}
	return result, nil
}

func checkSnapshot(ref resource.Reference, raw []byte, expected snapshot) error {
	actual, err := readSnapshot(ref, raw)
	if err != nil {
		return err
	}
	if actual != expected {
		return fmt.Errorf("Dependency %s changed during discovery or waiting; retry deployment", ref)
	}
	return nil
}

func waitLevels(
	ctx context.Context,
	levels [][]resource.Reference,
	wait func(context.Context, resource.Reference) error,
) error {
	for _, level := range levels {
		if err := waitLevel(ctx, level, wait); err != nil {
			return err
		}
	}
	return nil
}

func waitLevel(
	ctx context.Context,
	level []resource.Reference,
	wait func(context.Context, resource.Reference) error,
) error {
	for start := 0; start < len(level); start += concurrencyDependencyWait {
		end := min(start+concurrencyDependencyWait, len(level))
		if err := waitBatch(ctx, level[start:end], wait); err != nil {
			return err
		}
	}
	return nil
}

func waitBatch(
	ctx context.Context,
	refs []resource.Reference,
	wait func(context.Context, resource.Reference) error,
) error {
	groupCtx, cancel := context.WithCancel(ctx)
	errs := make([]error, len(refs))
	var workers sync.WaitGroup
	for i, ref := range refs {
		workers.Add(1)
		go func(i int, ref resource.Reference) {
			defer workers.Done()
			if err := wait(groupCtx, ref); err != nil {
				errs[i] = fmt.Errorf("Unable to wait for dependency %s: %w", ref, err)
				cancel()
			}
		}(i, ref)
	}
	workers.Wait()
	cancel()
	return batchError(errs)
}

func batchError(errs []error) error {
	for _, err := range errs {
		if err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
	}
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}
