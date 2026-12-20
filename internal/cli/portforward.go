package cli

import (
	"context"
	"fmt"

	"github.com/nguiland/cluster-toolkit/internal/command"
	"github.com/nguiland/cluster-toolkit/internal/config"
	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/portforward"
)

type portForwardHandler struct {
	manager portforward.Manager
}

type portForwardConfig struct {
	namespace string
	detach    bool
}

func newPortForwardHandler(runner execx.Runner) portForwardHandler {
	return portForwardHandler{
		manager: portforward.Manager{Runner: runner},
	}
}

func (h portForwardHandler) run(
	ctx context.Context,
	cfg config.Config,
	args []string,
) error {
	config, err := h.parseOptions(cfg, args)
	if err != nil {
		return err
	}

	host := cfg.PortForwardHost

	if config.detach {
		return h.manager.Detach(ctx, cfg, config.namespace, host)
	}

	return h.manager.Watch(ctx, cfg, config.namespace, host)
}

func (h portForwardHandler) parseOptions(cfg config.Config, args []string) (portForwardConfig, error) {
	config := portForwardConfig{
		namespace: cfg.BootstrapNamespace,
		detach:    true,
	}

	if len(args) == 0 {
		return config, nil
	}

	if args[0] != command.OptionNoDetach {
		if len(args) != 1 {
			return portForwardConfig{}, h.usage()
		}

		config.namespace = args[0]
		return config, nil
	}

	config.detach = false

	if len(args) > 2 {
		return portForwardConfig{}, h.usage()
	}

	if len(args) == 2 {
		config.namespace = args[1]
	}

	return config, nil
}

func (h portForwardHandler) usage() error {
	return fmt.Errorf(
		"Usage: nguiland port-forward [--no-detach] [namespace]",
	)
}
