package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func (a App) suspendForgejoConsumers(ctx context.Context, state *deploymentState) error {
	var err error

	state.dependents, err = a.Flux.Dependents(
		ctx,
		state.namespace,
		state.bootstrapNamespace,
		infra.HelmReleaseForgejo,
	)
	if err != nil {
		return err
	}

	state.bootstrapDependents, err = a.Flux.Dependents(
		ctx,
		state.bootstrapNamespace,
		state.bootstrapNamespace,
		infra.HelmReleaseForgejo,
	)
	if err != nil {
		return err
	}

	if err = a.Flux.SetSuspended(ctx, state.namespace, state.dependents, true); err != nil {
		return err
	}

	return a.Flux.SetSuspended(ctx, state.bootstrapNamespace, state.bootstrapDependents, true)
}

func (a App) cleanupDeployment(state deploymentState) {
	background := context.Background()
	_ = a.Flux.SetSuspended(background, state.namespace, state.dependents, false)
	_ = a.Flux.SetSuspended(background, state.bootstrapNamespace, state.bootstrapDependents, false)
	a.Forgejo.Cleanup(background, state.bootstrapNamespace)
}

func (a App) prepareForgejo(ctx context.Context, environment string, state deploymentState) error {
	ref := resource.NewReference(state.namespace, infra.KustomizationPostgres, resource.TypeKustomization)
	if err := a.Flux.Ensure(ctx, ref, dependencyWaitTimeout, true); err != nil {
		return err
	}

	ref = resource.NewReference(state.bootstrapNamespace, infra.HelmReleaseForgejo, resource.TypeHelmRelease)
	if err := a.Flux.Ensure(ctx, ref, deploymentWaitTimeout, false); err != nil {
		return err
	}

	apiURL, err := a.Forgejo.APIURL(ctx, state.namespace)
	if err != nil {
		return err
	}

	if err = a.Forgejo.EnsureOrganization(
		ctx,
		state.namespace,
		state.bootstrapNamespace,
		apiURL,
		platformOrganization,
	); err != nil {
		return err
	}

	if err = a.Forgejo.EnsureBootstrapCredentials(ctx, state.namespace, state.bootstrapNamespace); err != nil {
		return err
	}

	if err = a.configureRegistryAuth(ctx, environment); err != nil {
		return err
	}

	ref = resource.NewReference(state.namespace, infra.KustomizationTektonCatalog, resource.TypeKustomization)
	if err = a.Flux.Ensure(ctx, ref, deploymentWaitTimeout, true); err != nil {
		return err
	}

	ref = resource.NewReference(state.bootstrapNamespace, infra.HelmRepositoryOciRegistry, resource.TypeHelmRepository)
	if err = a.wait(ctx, ref, resource.ConditionExists, dependencyWaitTimeout); err != nil {
		return err
	}

	pipelineReferences := []resource.Reference{
		resource.NewReference(infra.NamespaceTektonCatalog, infra.PipelineGoDocker, resource.TypePipeline),
		resource.NewReference(infra.NamespaceTektonCatalog, infra.PipelineHelmPublish, resource.TypePipeline),
	}

	for _, pipelineRef := range pipelineReferences {
		if err = a.wait(ctx, pipelineRef, resource.ConditionExists, deploymentWaitTimeout); err != nil {
			return err
		}
	}

	return nil
}

func (a App) publishRegistryProvisioner(ctx context.Context, state deploymentState) error {
	if err := a.pair(ctx, pipelinePair{
		namespace:                 state.namespace,
		bootstrapNamespace:        state.bootstrapNamespace,
		organization:              platformOrganization,
		imageRepository:           forgejoRegistryProvisionerImageRepository,
		chartRepository:           forgejoRegistryProvisionerChartRepository,
		imageManifestRelativePath: forgejoRegistryProvisionerImageManifest,
		chartManifestRelativePath: forgejoRegistryProvisionerChartManifest,
	}); err != nil {
		return err
	}

	if slices.Contains(state.bootstrapDependents, infra.HelmReleaseForgejoRegistryProvisioner) {
		if err := a.Flux.SetSuspended(
			ctx,
			state.bootstrapNamespace,
			[]string{infra.HelmReleaseForgejoRegistryProvisioner},
			false,
		); err != nil {
			return err
		}
	}

	ref := resource.NewReference(state.bootstrapNamespace, infra.HelmReleaseForgejoRegistryProvisioner, resource.TypeHelmRelease)
	if err := a.Flux.Ensure(ctx, ref, deploymentWaitTimeout, false); err != nil {
		return err
	}

	ref = resource.NewReference(state.bootstrapNamespace, infra.ResourceRegistryCredentials, resource.TypeForgejoRegistryCredentials)
	if err := a.wait(ctx, ref, resource.ConditionReady, dependencyWaitTimeout); err != nil {
		return err
	}

	return a.verifyHandoff(ctx, state.bootstrapNamespace)
}

func (a App) publishGitEventListener(ctx context.Context, state deploymentState) error {
	if err := a.pair(ctx, pipelinePair{
		namespace:                 state.namespace,
		bootstrapNamespace:        state.bootstrapNamespace,
		organization:              platformOrganization,
		imageRepository:           gitEventListenerImageRepository,
		chartRepository:           gitEventListenerChartRepository,
		imageManifestRelativePath: gitEventListenerImageManifest,
		chartManifestRelativePath: gitEventListenerChartManifest,
	}); err != nil {
		return err
	}

	if _, err := kubectl.Get(
		ctx,
		a.Runner, string(resource.TypeHelmRelease), infra.HelmReleaseGitEventListener,
		kubectl.OptionNamespace, state.bootstrapNamespace,
	); err == nil {
		chart := state.bootstrapNamespace + "-" + infra.HelmReleaseGitEventListener
		ref := resource.NewReference(state.bootstrapNamespace, chart, resource.TypeHelmChart)
		if err = a.wait(ctx, ref, resource.ConditionExists, chartWaitTimeout); err != nil {
			return err
		}

		if err = a.Flux.Reconcile(ctx, ref); err != nil {
			return err
		}
	}

	if err := a.Flux.SetSuspended(ctx, state.namespace, state.dependents, false); err != nil {
		return err
	}

	if err := a.Flux.SetSuspended(ctx, state.bootstrapNamespace, state.bootstrapDependents, false); err != nil {
		return err
	}

	ref := resource.NewReference(state.bootstrapNamespace, infra.HelmReleaseGitEventListener, resource.TypeHelmRelease)
	return a.Flux.Ensure(ctx, ref, deploymentWaitTimeout, true)
}

func (a App) verifyHandoff(ctx context.Context, namespace string) error {
	raw, err := kubectl.Get(
		ctx,
		a.Runner, string(resource.TypeSecret), infra.SecretForgejoDockerConfig,
		kubectl.OptionNamespace, namespace, kubectl.OptionOutput, kubectl.OutputJSON,
	)
	if err != nil {
		return err
	}

	var secret struct {
		Metadata struct {
			Annotations     map[string]string `json:"annotations"`
			OwnerReferences []struct {
				Kind       resource.Kind
				Name       string
				Controller *bool
			} `json:"ownerReferences"`
		} `json:"metadata"`
	}

	if err = json.Unmarshal([]byte(raw), &secret); err != nil {
		return err
	}

	managed := false
	for _, owner := range secret.Metadata.OwnerReferences {
		if owner.Kind == resource.KindForgejoRegistryCredentials &&
			owner.Name == infra.ResourceRegistryCredentials &&
			owner.Controller != nil &&
			*owner.Controller {
			managed = true
		}
	}

	if secret.Metadata.Annotations[forgejoBootstrapNamespaceAnnotation] != "" || !managed {
		return fmt.Errorf(
			"%s did not take ownership of %s/%s",
			resource.KindForgejoRegistryCredentials,
			namespace,
			infra.SecretForgejoDockerConfig,
		)
	}

	return nil
}
