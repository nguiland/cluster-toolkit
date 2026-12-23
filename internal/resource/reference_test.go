package resource

import "testing"

func TestReferenceString_KindIsProvided_UseLowercaseKind(t *testing.T) {
	tests := []struct {
		kind Kind
		want string
	}{
		{KindOCIRepository, "platform/ocirepository/example"},
		{KindStatefulSet, "platform/statefulset/example"},
	}
	for _, tt := range tests {
		ref := NewReference("platform", "example", tt.kind)
		if got := ref.String(); got != tt.want {
			t.Errorf("reference for %s = %q, want %q", tt.kind, got, tt.want)
		}
	}
}
