package deploy

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/pipeline"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

// waitSharedDependencies verifies prerequisites shared by the publication pipelines.
// It is deliberately called once per deployment, not once per pipeline.
func (o Orchestrator) waitSharedDependencies(ctx context.Context, bootstrapNamespace string) error {
	references := []resource.Reference{
		resource.NewReference(bootstrapNamespace, infra.SecretForgejoDockerConfig, resource.TypeSecret),
		resource.NewReference(bootstrapNamespace, infra.SecretSshCredentials, resource.TypeSecret),
		resource.NewReference(bootstrapNamespace, infra.ServiceAccountTektonPipelineRunner, resource.TypeServiceAccount),
	}

	for _, ref := range references {
		if err := o.wait(ctx, ref, resource.ConditionExists, timeoutDependencyWait); err != nil {
			return err
		}
	}

	return nil
}

func (o Orchestrator) ensureRepo(ctx context.Context, bootstrapNamespace, repo string) error {
	ref := resource.NewReference(bootstrapNamespace, repo, resource.TypeGitRepository)
	return o.Flux.Ensure(ctx, ref, timeoutDependencyWait, false)
}

func (o Orchestrator) runPipelineBatch(ctx context.Context, batch pipelineBatch) error {
	if len(batch.entries) == 0 {
		return fmt.Errorf("Pipeline batch must contain at least one pipeline")
	}
	for i, entry := range batch.entries {
		if strings.TrimSpace(entry.repository) == "" || strings.TrimSpace(entry.manifest) == "" {
			return fmt.Errorf("Pipeline batch entry %d requires a repository and manifest path", i+1)
		}
	}

	errs := make(chan error, len(batch.entries))
	var wg sync.WaitGroup

	for _, entry := range batch.entries {
		wg.Add(1)
		go func(repo string) {
			defer wg.Done()
			errs <- o.ensureRepo(ctx, batch.bootstrapNamespace, repo)
		}(entry.repository)
	}

	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			return fmt.Errorf("Unable to prepare %s repositories: %w", resource.KindPipelineRun, err)
		}
	}

	requests := make([]pipeline.Request, 0, len(batch.entries))
	for _, entry := range batch.entries {
		requests = append(requests, pipeline.Request{
			Namespace:            batch.namespace,
			BootstrapNamespace:   batch.bootstrapNamespace,
			ManifestRelativePath: entry.manifest,
			Organization:         batch.organization,
			Label:                entry.label,
		})
	}
	return o.Pipelines.RunMany(ctx, requests)
}
