package dependencies

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/nguiland/cluster-toolkit/internal/flux/object"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

type snapshot struct {
	uid            string
	generation     int64
	ownerName      string
	ownerNamespace string
	existenceOnly  bool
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
