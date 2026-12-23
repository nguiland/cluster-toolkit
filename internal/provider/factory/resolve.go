package factory

import (
	"fmt"
	"strings"

	"github.com/nguiland/cluster-toolkit/internal/config"
	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/provider"
	"github.com/nguiland/cluster-toolkit/internal/provider/dockerdesktop"
)

// Resolve returns the configured LocalClusterProvider when env is "local".
func Resolve(cfg config.Config, env string, runner execx.Runner) (provider.LocalClusterProvider, bool, error) {
	if !strings.EqualFold(strings.TrimSpace(env), infra.NamespaceLocal) {
		return nil, false, nil
	}

	providerName := strings.ToLower(cfg.LocalClusterProvider)
	switch providerName {
	case config.ProviderDockerDesktop:
		p := dockerdesktop.New(cfg, runner)
		if node := cfg.DockerDesktopNode; node != "" {
			p.Node = node
		}
		return p, true, nil
	default:
		return nil, false, fmt.Errorf("Unsupported local cluster provider %q", providerName)
	}
}
