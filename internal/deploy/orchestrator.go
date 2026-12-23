package deploy

import (
	"github.com/nguiland/cluster-toolkit/internal/config"
	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/flux"
	"github.com/nguiland/cluster-toolkit/internal/forgejo"
	"github.com/nguiland/cluster-toolkit/internal/pipeline"
)

type Orchestrator struct {
	Runner    execx.Runner
	Flux      flux.Client
	Pipelines pipeline.Client
	Forgejo   forgejo.Client
	cfg       config.Config
}

func New(cfg config.Config, runner execx.Runner) Orchestrator {
	return Orchestrator{
		Runner: runner,
		Flux:   flux.New(runner),
		Pipelines: pipeline.Client{
			Runner:         runner,
			MonitorEnabled: cfg.WaitResourceAnimate,
		},
		Forgejo: forgejo.Client{Runner: runner},
		cfg:     cfg,
	}
}
