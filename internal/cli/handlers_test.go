package cli

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nguiland/cluster-toolkit/internal/config"
	"github.com/nguiland/cluster-toolkit/internal/execx"
)

func TestSetupCluster_ArgumentsAreInvalid_ReturnUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"local"}, {"local", "main", "extra"}} {
		err := setupCluster(context.Background(), config.Config{}, args, execx.Runner{})
		if err == nil || err.Error() != "Usage: nguiland setup <cluster> <branch>" {
			t.Errorf("args %v: got error %v", args, err)
		}
	}
}

func TestSetupCluster_ArgumentsAreBlank_ReturnError(t *testing.T) {
	tests := []struct {
		args []string
		want string
	}{
		{[]string{" ", "main"}, "A cluster is required"},
		{[]string{"local", "\t"}, "A branch is required"},
	}
	for _, tt := range tests {
		err := setupCluster(context.Background(), config.Config{}, tt.args, execx.Runner{})
		if err == nil || err.Error() != tt.want {
			t.Errorf("args %q: got error %v, want %q", tt.args, err, tt.want)
		}
	}
}

func TestSetupCluster_ArgumentsHaveSurroundingWhitespace_TrimBeforeBootstrapping(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test flux uses a shell script")
	}
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "age-key")
	if err := os.WriteFile(keyPath, []byte("AGE-SECRET-KEY-TEST\n"), 0600); err != nil {
		t.Fatal(err)
	}
	fluxPath := filepath.Join(dir, "flux")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$SETUP_TEST_ARGS\"\nexit 1\n"
	if err := os.WriteFile(fluxPath, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	argsPath := filepath.Join(dir, "args")
	t.Setenv("SETUP_TEST_ARGS", argsPath)
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.WriteString("y\n"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	stdin := os.Stdin
	os.Stdin = reader
	t.Cleanup(func() {
		os.Stdin = stdin
		_ = reader.Close()
	})

	err = setupCluster(context.Background(), config.Config{SopsAgeKeyFile: keyPath},
		[]string{" int\t", " main\n"}, execx.Runner{Flux: fluxPath})
	if err == nil {
		t.Fatal("expected the test flux command to fail")
	}
	args, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"\n--path=clusters/int\n", "\n--branch=main\n"} {
		if !strings.Contains(string(args), want) {
			t.Errorf("flux arguments = %q, want %q", args, want)
		}
	}
}
