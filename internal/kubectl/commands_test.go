package kubectl

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func TestCommands_ResourceTypeIsProvided_PreserveArgumentOrder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test kubectl uses a shell script")
	}

	dir := t.TempDir()
	argsPath := filepath.Join(dir, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$KUBECTL_TEST_ARGS\"\nprintf result\n"
	if err := os.WriteFile(filepath.Join(dir, "kubectl"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("KUBECTL_TEST_ARGS", argsPath)

	ctx := context.Background()
	runner := execx.Runner{}
	args := []string{"example", "--namespace", "platform"}
	tests := []struct {
		command string
		run     func(*testing.T) error
	}{
		{"get", func(t *testing.T) error {
			got, err := Get(ctx, runner, resource.TypeService, args...)
			if err == nil && got != "result" {
				t.Errorf("Get output = %q, want result", got)
			}
			return err
		}},
		{"describe", func(t *testing.T) error {
			got, err := Describe(ctx, runner, resource.TypeService, args...)
			if err == nil && got != "result" {
				t.Errorf("Describe output = %q, want result", got)
			}
			return err
		}},
		{"annotate", func(*testing.T) error { return AnnotateQuietStdout(ctx, runner, resource.TypeService, args...) }},
		{"delete", func(*testing.T) error { return DeleteQuietStdout(ctx, runner, resource.TypeService, args...) }},
		{"patch", func(*testing.T) error { return PatchQuietStdout(ctx, runner, resource.TypeService, args...) }},
		{"scale", func(*testing.T) error { return Scale(ctx, runner, resource.TypeService, args...) }},
	}

	for _, tt := range tests {
		t.Run(tt.command, func(t *testing.T) {
			if err := tt.run(t); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(argsPath)
			if err != nil {
				t.Fatal(err)
			}
			got := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
			want := append([]string{tt.command, "service"}, args...)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("arguments = %q, want %q", got, want)
			}
		})
	}
}
