package waiter

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func TestCheckConditions_StatusContainsConditions_InterpretReadyAndFailure(t *testing.T) {
	for _, tt := range []struct {
		name      string
		raw       string
		condition string
		wantReady bool
		wantError bool
	}{
		{"ready", `{"status":{"conditions":[{"type":"Ready","status":"True"}]}}`, resource.ConditionReady, true, false},
		{"flux timestamp", `{"status":{"conditions":[{"type":"Ready","status":"True","lastTransitionTime":"2026-01-02T03:04:05Z","observedGeneration":2}]}}`, resource.ConditionReady, true, false},
		{"tekton timestamp and severity", `{"status":{"conditions":[{"type":"Succeeded","status":"True","lastTransitionTime":"2026-01-02T03:04:05Z","severity":"Warning"}]}}`, resource.ConditionSucceeded, true, false},
		{"tekton null timestamp", `{"status":{"conditions":[{"type":"Succeeded","status":"Unknown","lastTransitionTime":null}]}}`, resource.ConditionSucceeded, false, false},
		{"artifact failed", `{"status":{"conditions":[{"type":"Ready","status":"False","reason":"ArtifactFailed"}]}}`, resource.ConditionReady, false, true},
		{"pipeline failed", `{"status":{"conditions":[{"type":"Succeeded","status":"False","reason":"Failed"}]}}`, resource.ConditionSucceeded, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var status resourceStatus
			if err := json.Unmarshal([]byte(tt.raw), &status); err != nil {
				t.Fatal(err)
			}
			ready, err := checkConditions(status, tt.condition)
			if ready != tt.wantReady || (err != nil) != tt.wantError || (tt.wantError && !errors.Is(err, errTerminalFailure)) {
				t.Errorf("ready = %v, error = %v; want ready = %v, terminal error = %v", ready, err, tt.wantReady, tt.wantError)
			}
		})
	}
}

func TestWait_ConditionDataIsInvalid_ReturnDecodeError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test kubectl uses a shell script")
	}
	path := filepath.Join(t.TempDir(), "kubectl")
	script := `#!/bin/sh
printf '%s' "$WAITER_TEST_STATUS"
`
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	w := ResourceWaiter{Runner: execx.Runner{Kubectl: path}}
	tests := []struct {
		name      string
		kind      resource.Kind
		condition string
		raw       string
		detail    string
	}{
		{"TektonTimestamp", resource.KindPipelineRun, resource.ConditionSucceeded, `{"status":{"conditions":[{"type":"Succeeded","status":"True","lastTransitionTime":"invalid"}]}}`, "invalid"},
		{"FluxObservedGeneration", resource.KindKustomization, resource.ConditionReady, `{"status":{"conditions":[{"type":"Ready","status":"True","observedGeneration":"invalid"}]}}`, "observedGeneration"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("WAITER_TEST_STATUS", tt.raw)
			ref := resource.NewReference("platform", "example", tt.kind)
			err := w.Wait(context.Background(), ref, tt.condition, "1s")
			if err == nil || !strings.Contains(err.Error(), "Unable to parse status of "+ref.String()) || !strings.Contains(err.Error(), tt.detail) {
				t.Fatalf("error = %v, want status decoding error", err)
			}
		})
	}
}

func TestCheck_KubectlGetFails_ContinueWaiting(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test kubectl uses a shell script")
	}
	path := filepath.Join(t.TempDir(), "kubectl")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 1\n"), 0755); err != nil {
		t.Fatal(err)
	}
	w := ResourceWaiter{Runner: execx.Runner{Kubectl: path}}
	ref := resource.NewReference("platform", "example", resource.KindPipelineRun)
	ready, err := w.check(context.Background(), ref, resource.ConditionSucceeded)
	if ready || err != nil {
		t.Fatalf("ready = %v, error = %v; want pending without error", ready, err)
	}
}

func TestCheckContainerStatuses_ContainerStatesVary_ReportTerminalWaitingReasons(t *testing.T) {
	tests := []struct {
		name      string
		raw       string
		wantError bool
	}{
		{"NoState", `{"status":{"containerStatuses":[{}]}}`, false},
		{"Running", `{"status":{"containerStatuses":[{"state":{"running":{}}}]}}`, false},
		{"Waiting", `{"status":{"containerStatuses":[{"state":{"waiting":{"reason":"ContainerCreating"}}}]}}`, false},
		{"CrashLoop", `{"status":{"containerStatuses":[{"state":{"waiting":{"reason":"CrashLoopBackOff"}}}]}}`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var status resourceStatus
			if err := json.Unmarshal([]byte(tt.raw), &status); err != nil {
				t.Fatal(err)
			}
			_, err := checkContainerStatuses(status)
			if (err != nil) != tt.wantError || (tt.wantError && !errors.Is(err, errTerminalFailure)) {
				t.Fatalf("Unexpected error: %v", err)
			}
		})
	}
}
