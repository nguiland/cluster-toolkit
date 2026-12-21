package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func (a App) cleanupDeployment(state *deploymentState) error {
	background := context.Background()
	var result error
	for _, ref := range state.dependents.Plan.Ordered() {
		result = errors.Join(result, a.Flux.ResumeDependents(background, &state.dependents, []resource.Reference{ref}))
	}
	a.Forgejo.Cleanup(background, state.bootstrapNamespace)
	return result
}

func (a App) prepareForgejo(ctx context.Context, environment string, state deploymentState) error {
	release := resource.NewReference(state.bootstrapNamespace, infra.HelmReleaseForgejo, resource.TypeHelmRelease)
	bootstrap := resource.NewReference(state.namespace, infra.KustomizationForgejoReleases, resource.TypeKustomization)
	if err := a.Flux.WaitDependencies(ctx, release, bootstrap, deploymentWaitTimeout); err != nil {
		return err
	}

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

func (a App) publishRegistryProvisioner(ctx context.Context, state *deploymentState) error {
	provisioner := resource.NewReference(state.bootstrapNamespace, infra.HelmReleaseForgejoRegistryProvisioner, resource.TypeHelmRelease)
	through := state.dependents.Plan.Through(provisioner)
	for _, ref := range through {
		if state.dependents.PreviouslySuspended(ref) {
			return fmt.Errorf("Cannot prepare registry provisioner: %s was already suspended", ref)
		}
	}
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

	if err := a.Flux.ResumeDependents(ctx, &state.dependents, through); err != nil {
		return err
	}

	ref := provisioner
	if err := a.Flux.Ensure(ctx, ref, deploymentWaitTimeout, false); err != nil {
		return err
	}

	ref = resource.NewReference(state.bootstrapNamespace, infra.ResourceRegistryCredentials, resource.TypeForgejoRegistryCredentials)
	if err := a.wait(ctx, ref, resource.ConditionReady, dependencyWaitTimeout); err != nil {
		return err
	}

	return a.verifyHandoff(ctx, state.bootstrapNamespace)
}

func (a App) publishGitEventListener(ctx context.Context, state *deploymentState) error {
	listener := resource.NewReference(state.bootstrapNamespace, infra.HelmReleaseGitEventListener, resource.TypeHelmRelease)
	if state.dependents.PreviouslySuspended(listener) {
		return fmt.Errorf("Cannot prepare git event listener: %s was already suspended", listener)
	}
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
		a.Runner, resource.TypeHelmRelease, infra.HelmReleaseGitEventListener,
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

	if err := a.Flux.ResumeDependents(ctx, &state.dependents, state.dependents.Plan.Ordered()); err != nil {
		return err
	}

	return a.Flux.Ensure(ctx, listener, deploymentWaitTimeout, true)
}

func (a App) verifyHandoff(ctx context.Context, namespace string) error {
	raw, err := kubectl.Get(
		ctx,
		a.Runner, resource.TypeSecret, infra.SecretForgejoDockerConfig,
		kubectl.OptionNamespace, namespace, kubectl.OptionOutput, kubectl.OutputJSON,
	)
	if err != nil {
		return err
	}

	var secret resource.MetadataObject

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
