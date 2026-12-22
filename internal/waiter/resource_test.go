package waiter

import (
	"encoding/json"
	"errors"
	"testing"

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
