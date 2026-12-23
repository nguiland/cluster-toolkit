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

func TestCommands_ResourceKindIsProvided_PreserveArgumentOrder(t *testing.T) {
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
			got, err := Get(ctx, runner, resource.KindServiceAccount, args...)
			if err == nil && got != "result" {
				t.Errorf("Get output = %q, want result", got)
			}
			return err
		}},
		{"describe", func(t *testing.T) error {
			got, err := Describe(ctx, runner, resource.KindServiceAccount, args...)
			if err == nil && got != "result" {
				t.Errorf("Describe output = %q, want result", got)
			}
			return err
		}},
		{"annotate", func(*testing.T) error { return AnnotateQuietStdout(ctx, runner, resource.KindServiceAccount, args...) }},
		{"delete", func(*testing.T) error { return DeleteQuietStdout(ctx, runner, resource.KindServiceAccount, args...) }},
		{"patch", func(*testing.T) error { return PatchQuietStdout(ctx, runner, resource.KindServiceAccount, args...) }},
		{"scale", func(*testing.T) error { return Scale(ctx, runner, resource.KindServiceAccount, args...) }},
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
			want := append([]string{tt.command, "serviceaccount"}, args...)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("arguments = %q, want %q", got, want)
			}
		})
	}
}

func TestPortForward_ResolvedKubectlIsProvided_UseResolvedExecutable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test kubectl uses a shell script")
	}
	path := filepath.Join(t.TempDir(), "kubectl")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	cmd := PortForward(context.Background(), execx.Runner{Kubectl: path}, PortForwardArgs{
		Host: "localhost", Port: "9001", Service: "example", Target: "80", Namespace: "platform",
	})
	output, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	want := "port-forward\n--address=localhost\nsvc/example\n9001:80\n-n\nplatform\n"
	if string(output) != want {
		t.Errorf("arguments = %q, want %q", output, want)
	}
}
