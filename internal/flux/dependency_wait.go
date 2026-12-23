package flux

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
	"github.com/nguiland/cluster-toolkit/internal/waiter"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	labelKustomizationName      = "kustomize.toolkit.fluxcd.io/name"
	labelKustomizationNamespace = "kustomize.toolkit.fluxcd.io/namespace"
	concurrencyDependencyWait   = 4
)

type dependencySnapshot struct {
	uid            string
	generation     int64
	ownerName      string
	ownerNamespace string
	existenceOnly  bool
}

type dependencyState struct {
	Metadata metav1.ObjectMeta `json:"metadata"`
	Spec     struct {
		Type string `json:"type"`
	} `json:"spec"`
	Status struct {
		ObservedGeneration int64              `json:"observedGeneration"`
		Conditions         []metav1.Condition `json:"conditions"`
	} `json:"status"`
}

// WaitDependencies discovers and waits for the target, its managing Kustomization,
// and their supported dependencies. The managing Kustomization is identified by
// the target's Flux labels; bootstrap is used during discovery while the target
// is missing. Secrets, ConfigMaps, and OCI HelmRepositories are checked for
// existence; other resources must be ready.
func (c Client) WaitDependencies(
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

	result, err := c.discoverDependencyGraph(ctx, target, bootstrap, timeout)
	if err != nil {
		return err
	}
	levels, err := result.graph.levels()
	if err != nil {
		return err
	}
	return c.waitAndVerifyDependencies(ctx, levels, timeout, result.snapshots)
}

type dependencyDiscoveryResult struct {
	graph          dependencyGraph
	missing        []resource.Reference
	snapshots      map[resource.Reference]dependencySnapshot
	owner          resource.Reference
	ownerCondition string
}

func (c Client) discoverDependencyGraph(
	ctx context.Context,
	target, bootstrap resource.Reference,
	timeout string,
) (dependencyDiscoveryResult, error) {
	var result dependencyDiscoveryResult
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
		intervalDefaultPoll,
		func(ctx context.Context) (bool, error) {
			var complete bool
			var err error
			result, complete, err = c.discoverDependencySnapshot(ctx, target, bootstrap)
			if err == nil {
				missing = reportMissingResources(ctx, taskName, target, result.missing, missing)
				ownerProgress = reportDiscoveryOwner(result, ownerProgress)
			}
			return complete, err
		},
	)
	if err != nil {
		return dependencyDiscoveryResult{}, dependencyDiscoveryError(target, result.missing, err)
	}
	return result, nil
}

func reportDiscoveryOwner(result dependencyDiscoveryResult, previous string) string {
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

func (c Client) discoverDependencySnapshot(
	ctx context.Context,
	target, bootstrap resource.Reference,
) (dependencyDiscoveryResult, bool, error) {
	var result dependencyDiscoveryResult
	owner, err := c.targetOwner(ctx, target, bootstrap)
	if err != nil {
		return result, false, err
	}
	result.snapshots = make(map[resource.Reference]dependencySnapshot)
	result.owner = owner
	result.ownerCondition = "not found"
	read := func(ctx context.Context, ref resource.Reference) ([]byte, bool, error) {
		return c.readDiscoveryDependency(ctx, ref, &result)
	}
	result.graph, result.missing, err = discoverDependencies(ctx, []resource.Reference{owner, target}, read)
	if err != nil || len(result.missing) > 0 {
		return result, false, err
	}
	currentOwner, err := c.targetOwner(ctx, target, bootstrap)
	if err != nil {
		return result, false, err
	}
	return result, currentOwner == owner, nil
}

func (c Client) readDiscoveryDependency(
	ctx context.Context,
	ref resource.Reference,
	result *dependencyDiscoveryResult,
) ([]byte, bool, error) {
	raw, found, err := c.readDependencyWithSnapshot(ctx, ref, result.snapshots)
	if err != nil || !found || ref != result.owner {
		return raw, found, err
	}
	var object dependencyState
	if err := json.Unmarshal(raw, &object); err != nil {
		return nil, false, fmt.Errorf("Unable to parse status of %s: %w", result.owner, err)
	}
	result.ownerCondition = "Ready=Unknown (no Ready condition)"
	for _, condition := range object.Status.Conditions {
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

func (c Client) readDependencyWithSnapshot(
	ctx context.Context,
	ref resource.Reference,
	snapshots map[resource.Reference]dependencySnapshot,
) ([]byte, bool, error) {
	raw, found, err := c.readDependency(ctx, ref)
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

func dependencyDiscoveryError(target resource.Reference, missing []resource.Reference, err error) error {
	if len(missing) == 0 {
		return fmt.Errorf("Unable to discover dependencies for %s: %w", target, err)
	}
	var names []string
	for _, ref := range missing {
		names = append(names, ref.String())
	}
	return fmt.Errorf("Unable to discover dependencies; missing %s: %w", strings.Join(names, ", "), err)
}

func (c Client) waitAndVerifyDependencies(
	ctx context.Context,
	levels [][]resource.Reference,
	timeout string,
	snapshots map[resource.Reference]dependencySnapshot,
) error {
	if err := waitDependencyLevels(ctx, levels, func(ctx context.Context, ref resource.Reference) error {
		return c.waitDependency(ctx, ref, timeout, snapshots[ref])
	}); err != nil {
		return err
	}
	return waitDependencyLevels(ctx, levels, func(ctx context.Context, ref resource.Reference) error {
		return c.verifyDependency(ctx, ref, timeout, snapshots)
	})
}

func (c Client) verifyDependency(
	ctx context.Context,
	ref resource.Reference,
	timeout string,
	snapshots map[resource.Reference]dependencySnapshot,
) error {
	raw, found, err := c.readDependency(ctx, ref)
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
	ready, err := dependencyReady(ref, raw)
	if err != nil {
		return err
	}
	if !ready {
		return c.waitDependency(ctx, ref, timeout, snapshot)
	}
	return nil
}

func (c Client) targetOwner(
	ctx context.Context,
	target, bootstrap resource.Reference,
) (resource.Reference, error) {
	raw, found, err := c.readDependency(ctx, target)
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

func (c Client) readDependency(ctx context.Context, ref resource.Reference) ([]byte, bool, error) {
	output := kubectl.OutputJSON
	if ref.Kind == resource.KindSecret || ref.Kind == resource.KindConfigMap {
		output = "name"
	}
	raw, err := kubectl.Get(
		ctx,
		c.Runner,
		ref.Kind,
		ref.Name,
		kubectl.OptionNamespace, ref.Namespace,
		kubectl.OptionIgnoreNotFound,
		kubectl.OptionOutput, output,
	)
	if err != nil {
		if ctx.Err() != nil {
			return nil, false, ctx.Err()
		}
		return nil, false, err
	}
	return []byte(raw), strings.TrimSpace(raw) != "", nil
}

func (c Client) waitDependency(ctx context.Context, ref resource.Reference, timeout string, snapshot dependencySnapshot) error {
	description := resource.DescriptionToBeReady
	if ref.Kind == resource.KindSecret || ref.Kind == resource.KindConfigMap || snapshot.existenceOnly {
		description = resource.DescriptionToExist
	}
	return waiter.PollCondition(
		ctx,
		ref.String(),
		fmt.Sprintf(waiter.FormatWaitMessage, ref.Kind.Lower(), ref.Name, description, ref.Namespace),
		fmt.Sprintf(waiter.FormatWaitDetail, description, ref.Namespace),
		timeout,
		intervalDefaultPoll,
		func(ctx context.Context) (bool, error) {
			raw, found, err := c.readDependency(ctx, ref)
			if err != nil {
				return false, fmt.Errorf("Unable to check %s: %w", ref, err)
			}
			if !found || ref.Kind == resource.KindSecret || ref.Kind == resource.KindConfigMap {
				return found, nil
			}
			if err := checkSnapshot(ref, raw, snapshot); err != nil {
				return false, err
			}
			return dependencyReady(ref, raw)
		},
	)
}

func readSnapshot(ref resource.Reference, raw []byte) (dependencySnapshot, error) {
	var object dependencyState
	if err := json.Unmarshal(raw, &object); err != nil {
		return dependencySnapshot{}, fmt.Errorf("Unable to parse %s: %w", ref, err)
	}
	if object.Metadata.UID == "" || object.Metadata.Generation == 0 {
		return dependencySnapshot{}, fmt.Errorf("Missing identity or generation for dependency %s", ref)
	}
	snapshot := dependencySnapshot{
		uid:           string(object.Metadata.UID),
		generation:    object.Metadata.Generation,
		existenceOnly: isOCIHelmRepository(ref, object.Spec.Type),
	}
	if ref.Kind == resource.KindHelmRelease {
		snapshot.ownerName = object.Metadata.Labels[labelKustomizationName]
		snapshot.ownerNamespace = object.Metadata.Labels[labelKustomizationNamespace]
	}
	return snapshot, nil
}

func checkSnapshot(ref resource.Reference, raw []byte, expected dependencySnapshot) error {
	actual, err := readSnapshot(ref, raw)
	if err != nil {
		return err
	}
	if actual != expected {
		return fmt.Errorf("Dependency %s changed during discovery or waiting; retry deployment", ref)
	}
	return nil
}

func dependencyReady(ref resource.Reference, raw []byte) (bool, error) {
	var object dependencyState
	if err := json.Unmarshal(raw, &object); err != nil {
		return false, fmt.Errorf("Unable to parse status of %s: %w", ref, err)
	}
	if isOCIHelmRepository(ref, object.Spec.Type) {
		return true, nil
	}
	if object.Metadata.Generation == 0 ||
		object.Status.ObservedGeneration != object.Metadata.Generation {
		return false, nil
	}
	for _, condition := range object.Status.Conditions {
		if condition.Type != "Ready" {
			continue
		}
		return condition.Status == metav1.ConditionTrue, nil
	}
	return false, nil
}

func isOCIHelmRepository(ref resource.Reference, sourceType string) bool {
	return ref.Kind == resource.KindHelmRepository && sourceType == "oci"
}

func waitDependencyLevels(
	ctx context.Context,
	levels [][]resource.Reference,
	wait func(context.Context, resource.Reference) error,
) error {
	for _, level := range levels {
		if err := waitDependencyLevel(ctx, level, wait); err != nil {
			return err
		}
	}
	return nil
}

func waitDependencyLevel(
	ctx context.Context,
	level []resource.Reference,
	wait func(context.Context, resource.Reference) error,
) error {
	for start := 0; start < len(level); start += concurrencyDependencyWait {
		end := min(start+concurrencyDependencyWait, len(level))
		if err := waitDependencyBatch(ctx, level[start:end], wait); err != nil {
			return err
		}
	}
	return nil
}

func waitDependencyBatch(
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
	return dependencyWaitError(errs)
}

func dependencyWaitError(errs []error) error {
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
