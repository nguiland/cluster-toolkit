package dependencies

import (
	"time"

	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/waiter"
)

type Coordinator struct {
	Runner execx.Runner
	Poll   time.Duration
}

func New(runner execx.Runner) Coordinator {
	return Coordinator{Runner: runner, Poll: waiter.DefaultPollInterval}
}
