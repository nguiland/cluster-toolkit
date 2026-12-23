package dependencies

import (
	"strings"
	"testing"

	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func TestCheckSnapshot_ResourceIdentityGenerationOrOwnerChanges_DetectChanges(t *testing.T) {
	ref := resource.NewReference("platform", "forgejo", resource.KindHelmRelease)
	original := []byte(`{"metadata":{"uid":"first","generation":1,"labels":{"kustomize.toolkit.fluxcd.io/name":"owner","kustomize.toolkit.fluxcd.io/namespace":"local"}}}`)
	snapshot, err := readSnapshot(ref, original)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name string
		raw  string
		want bool
	}{
		{"unchanged", string(original), false},
		{"recreated", strings.Replace(string(original), `"first"`, `"second"`, 1), true},
		{"spec changed", strings.Replace(string(original), `"generation":1`, `"generation":2`, 1), true},
		{"owner changed", strings.Replace(string(original), `"owner"`, `"other"`, 1), true},
		{"missing metadata", `{}`, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := checkSnapshot(ref, []byte(tt.raw), snapshot); (err != nil) != tt.want {
				t.Fatalf("error = %v, want error %v", err, tt.want)
			}
		})
	}
}
