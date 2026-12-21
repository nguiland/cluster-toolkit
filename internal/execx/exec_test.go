package execx

import (
	"context"
	"io"
	"os"
	"runtime"
	"testing"
)

func TestRunQuietStdout_CommandProducesOutput_DiscardStdout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test command uses sh")
	}
	oldStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	runErr := (Runner{}).RunQuietStdout(context.Background(), "sh", "-c", "printf 'patched\\n'")
	_ = w.Close()
	os.Stdout = oldStdout
	captured, readErr := io.ReadAll(r)
	_ = r.Close()
	if runErr != nil {
		t.Fatal(runErr)
	}
	if readErr != nil {
		t.Fatal(readErr)
	}
	if len(captured) != 0 {
		t.Fatalf("expected stdout to be discarded, got %q", captured)
	}
}

func TestPipeQuietStdout_CommandProducesOutput_DiscardStdout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test command uses sh")
	}
	oldStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	runErr := (Runner{}).PipeQuietStdout(context.Background(), []byte("input"), "sh", "-c", "cat; printf 'applied\\n'")
	_ = w.Close()
	os.Stdout = oldStdout
	captured, readErr := io.ReadAll(r)
	_ = r.Close()
	if runErr != nil {
		t.Fatal(runErr)
	}
	if readErr != nil {
		t.Fatal(readErr)
	}
	if len(captured) != 0 {
		t.Fatalf("expected stdout to be discarded, got %q", captured)
	}
}
