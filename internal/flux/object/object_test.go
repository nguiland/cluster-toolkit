package object

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func TestReady_StatusIsStaleOrNotReady_RequireCurrentReadyStatus(t *testing.T) {
	ref := resource.NewReference("platform", "forgejo", resource.KindHelmRelease)
	for _, tt := range []struct {
		generation, observed int
		status               string
		want                 bool
	}{
		{2, 1, "True", false},
		{2, 2, "False", false},
		{2, 2, "True", true},
	} {
		raw := fmt.Sprintf(`{"metadata":{"generation":%d},"status":{"observedGeneration":%d,"conditions":[{"type":"Ready","status":%q}]}}`, tt.generation, tt.observed, tt.status)
		got, err := Ready(ref, []byte(raw))
		if err != nil || got != tt.want {
			t.Errorf("generation %d, observed %d, status %s: got %v, error %v", tt.generation, tt.observed, tt.status, got, err)
		}
	}
}

func TestReady_ConditionTimestampIsInvalid_ReturnDecodeError(t *testing.T) {
	ref := resource.NewReference("platform", "forgejo", resource.KindHelmRelease)
	raw := `{"metadata":{"generation":1},"status":{"observedGeneration":1,"conditions":[{"type":"Ready","status":"True","lastTransitionTime":"invalid"}]}}`
	_, err := Ready(ref, []byte(raw))
	if err == nil || !strings.Contains(err.Error(), "Unable to parse status of "+ref.String()) || !strings.Contains(err.Error(), "invalid") {
		t.Fatalf("error = %v, want status decoding error", err)
	}
}

func TestReady_RepositoryUsesOCI_UseExistence(t *testing.T) {
	ref := resource.NewReference("platform", "registry", resource.KindHelmRepository)
	got, err := Ready(ref, []byte(`{"spec":{"type":"oci"}}`))
	if err != nil || !got {
		t.Fatalf("ready = %v, error = %v; want ready", got, err)
	}
	got, err = Ready(ref, []byte(`{"spec":{"type":"default"}}`))
	if err != nil || got {
		t.Fatalf("HTTP repository ready = %v, error = %v; want not ready", got, err)
	}
}
