package cli

import (
	"context"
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
