package deploy

import (
	"context"
	"fmt"
	"sync"

	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/pipeline"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

// waitSharedDependencies verifies prerequisites shared by both publication pairs.
// It is deliberately called once per deployment, not once per image/chart task.
func (o Orchestrator) waitSharedDependencies(ctx context.Context, bootstrapNamespace string) error {
	references := []resource.Reference{
		resource.NewReference(bootstrapNamespace, infra.SecretForgejoDockerConfig, resource.TypeSecret),
		resource.NewReference(bootstrapNamespace, infra.SecretSshCredentials, resource.TypeSecret),
		resource.NewReference(bootstrapNamespace, infra.ServiceAccountTektonPipelineRunner, resource.TypeServiceAccount),
	}

	for _, ref := range references {
		if err := o.wait(ctx, ref, resource.ConditionExists, dependencyWaitTimeout); err != nil {
			return err
		}
	}

	return nil
}

func (o Orchestrator) ensureRepo(ctx context.Context, bootstrapNamespace, repo string) error {
	ref := resource.NewReference(bootstrapNamespace, repo, resource.TypeGitRepository)
	return o.Flux.Ensure(ctx, ref, dependencyWaitTimeout, false)
}

func (o Orchestrator) pair(ctx context.Context, pair pipelinePair) error {
	repositories := []string{
		pair.imageRepository,
		pair.chartRepository,
	}

	errs := make(chan error, len(repositories))
	var wg sync.WaitGroup

	for _, repo := range repositories {
		wg.Add(1)
		go func(repo string) {
			defer wg.Done()
			errs <- o.ensureRepo(ctx, pair.bootstrapNamespace, repo)
		}(repo)
	}

	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			return fmt.Errorf("Unable to prepare %s repositories: %w", resource.KindPipelineRun, err)
		}
	}

	return o.Pipelines.RunMany(ctx, []pipeline.Request{
		{
			Namespace:            pair.namespace,
			BootstrapNamespace:   pair.bootstrapNamespace,
			ManifestRelativePath: pair.imageManifestRelativePath,
			Organization:         pair.organization,
			Label:                "image: " + pair.imageManifestRelativePath,
		},
		{
			Namespace:            pair.namespace,
			BootstrapNamespace:   pair.bootstrapNamespace,
			ManifestRelativePath: pair.chartManifestRelativePath,
			Organization:         pair.organization,
			Label:                "chart: " + pair.chartManifestRelativePath,
		},
	})
}
