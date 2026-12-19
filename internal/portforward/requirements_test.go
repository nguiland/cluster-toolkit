package portforward

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCheckRequirements_RequiredUtilityIsMissing_ReturnError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("port-forward utilities are Unix-specific")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if err := checkRequirements(false); err == nil || !strings.HasPrefix(err.Error(), "Port forwarding requires lsof on PATH:") {
		t.Fatalf("error = %v, want missing lsof message", err)
	}
	for _, name := range []string{"lsof", "kill"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := checkRequirements(false); err != nil {
		t.Fatal(err)
	}
	if err := checkRequirements(true); err == nil || !strings.HasPrefix(err.Error(), "Port forwarding requires pgrep on PATH:") {
		t.Fatalf("error = %v, want missing pgrep message", err)
	}
}
