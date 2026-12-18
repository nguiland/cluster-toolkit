package portforward

import (
	"github.com/nguiland/cluster-toolkit/internal/config"
	"github.com/nguiland/cluster-toolkit/internal/execx"
)

type Manager struct {
	Runner execx.Runner
	Config config.Config
}
