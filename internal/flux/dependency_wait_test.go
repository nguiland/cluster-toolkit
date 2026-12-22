package flux

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func TestWaitDependency_ResourceUsesExistenceOrReadiness_ReportActualCondition(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test kubectl uses a shell script")
	}
	path := filepath.Join(t.TempDir(), "kubectl")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf '%s\\n' \"$DEPENDENCY_WAIT_RAW\"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	client := New(execx.Runner{Kubectl: path})
	for _, tt := range []struct {
		name        string
		kind        resource.Type
		raw         string
		description string
	}{
		{"secret", resource.TypeSecret, "secret/example", "to exist"},
		{"configmap", resource.TypeConfigMap, "configmap/example", "to exist"},
		{"OCI HelmRepository", resource.TypeHelmRepository, `{"metadata":{"uid":"id","generation":1},"spec":{"type":"oci"}}`, "to exist"},
		{"HTTP HelmRepository", resource.TypeHelmRepository, `{"metadata":{"uid":"id","generation":1},"spec":{"type":"default"},"status":{"observedGeneration":1,"conditions":[{"type":"Ready","status":"True"}]}}`, "to be ready"},
		{"HelmRelease", resource.TypeHelmRelease, `{"metadata":{"uid":"id","generation":1},"status":{"observedGeneration":1,"conditions":[{"type":"Ready","status":"True","lastTransitionTime":"2026-01-02T03:04:05Z","observedGeneration":1}]}}`, "to be ready"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("DEPENDENCY_WAIT_RAW", tt.raw)
			ref := resource.NewReference("platform", "example", tt.kind)
			var snapshot dependencySnapshot
			if tt.kind != resource.TypeSecret && tt.kind != resource.TypeConfigMap {
				var err error
				snapshot, err = readSnapshot(ref, []byte(tt.raw))
				if err != nil {
					t.Fatal(err)
				}
			}
			var logs strings.Builder
			logx.SetOutputSink(func(data []byte) { _, _ = logs.Write(data) })
			t.Cleanup(func() { logx.SetOutputSink(nil) })
			if err := client.waitDependency(context.Background(), ref, "1s", snapshot); err != nil {
				t.Fatal(err)
			}
			want := "Waiting for " + string(tt.kind) + "/example " + tt.description + " in namespace platform"
			if !strings.Contains(logs.String(), want) {
				t.Errorf("log = %q, want %q", logs.String(), want)
			}
		})
	}
}
