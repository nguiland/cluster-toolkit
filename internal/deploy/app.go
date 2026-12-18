package deploy

import (
	"context"

	"github.com/nguiland/cluster-toolkit/internal/config"
	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/flux"
	"github.com/nguiland/cluster-toolkit/internal/forgejo"
	"github.com/nguiland/cluster-toolkit/internal/pipeline"
	"github.com/nguiland/cluster-toolkit/internal/resource"
	"github.com/nguiland/cluster-toolkit/internal/waiter"
)

type App struct {
	Runner    execx.Runner
	Flux      flux.Client
	Pipelines pipeline.Runner
	Forgejo   forgejo.Client
	cfg       config.Config
}

type pipelinePair struct {
	namespace                 string
	bootstrapNamespace        string
	organization              string
	imageRepository           string
	chartRepository           string
	imageManifestRelativePath string
	chartManifestRelativePath string
}

type deploymentState struct {
	namespace           string
	bootstrapNamespace  string
	dependents          []string
	bootstrapDependents []string
}

func New(cfg config.Config, runner execx.Runner) App {
	return App{
		Runner: runner,
		Flux:   flux.New(runner),
		Pipelines: pipeline.Runner{
			Cmd:            runner,
			MonitorEnabled: cfg.WaitResourceAnimate,
		},
		Forgejo: forgejo.Client{Runner: runner},
		cfg:     cfg,
	}
}

func (a App) wait(ctx context.Context, ref resource.Reference, condition, timeout string) error {
	return (waiter.ResourceWaiter{Runner: a.Runner}).Wait(ctx, ref, condition, timeout)
}
