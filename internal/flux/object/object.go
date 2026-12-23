package object

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type State struct {
	Metadata metav1.ObjectMeta `json:"metadata"`
	Spec     struct {
		Type string `json:"type"`
	} `json:"spec"`
	Status struct {
		ObservedGeneration     int64              `json:"observedGeneration"`
		LastHandledReconcileAt string             `json:"lastHandledReconcileAt"`
		Conditions             []metav1.Condition `json:"conditions"`
	} `json:"status"`
}

func Read(ctx context.Context, runner execx.Runner, ref resource.Reference) ([]byte, bool, error) {
	output := kubectl.OutputJSON
	if ref.Kind == resource.KindSecret || ref.Kind == resource.KindConfigMap {
		output = "name"
	}
	raw, err := kubectl.Get(
		ctx,
		runner,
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

func Ready(ref resource.Reference, raw []byte) (bool, error) {
	var state State
	if err := json.Unmarshal(raw, &state); err != nil {
		return false, fmt.Errorf("Unable to parse status of %s: %w", ref, err)
	}
	if IsOCIHelmRepository(ref, state.Spec.Type) {
		return true, nil
	}
	if state.Metadata.Generation == 0 ||
		state.Status.ObservedGeneration != state.Metadata.Generation {
		return false, nil
	}
	for _, condition := range state.Status.Conditions {
		if condition.Type != "Ready" {
			continue
		}
		return condition.Status == metav1.ConditionTrue, nil
	}
	return false, nil
}

func IsOCIHelmRepository(ref resource.Reference, sourceType string) bool {
	return ref.Kind == resource.KindHelmRepository && sourceType == "oci"
}
