package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/nguiland/cluster-toolkit/internal/flux/dependencies"
	"github.com/nguiland/cluster-toolkit/internal/flux/reconcile"
	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func (o Orchestrator) cleanupDeployment(state *deploymentState) error {
	background := context.Background()
	var result error
	for _, ref := range state.dependentSuspension.Plan.Ordered() {
		result = errors.Join(result, o.Flux.ResumeDependents(background, &state.dependentSuspension, []resource.Reference{ref}))
	}
	o.Forgejo.Cleanup(background, state.bootstrapNamespace)
	return result
}

func (o Orchestrator) prepareForgejo(ctx context.Context, environment string, state deploymentState) error {
	release := resource.NewReference(state.bootstrapNamespace, infra.HelmReleaseForgejo, resource.KindHelmRelease)
	bootstrap := resource.NewReference(state.namespace, infra.KustomizationForgejoReleases, resource.KindKustomization)
	if err := dependencies.New(o.Flux.Runner).Wait(ctx, release, bootstrap, timeoutDeploymentWait); err != nil {
		return err
	}

	ref := resource.NewReference(state.namespace, infra.KustomizationPostgres, resource.KindKustomization)
	if err := o.Flux.Ensure(ctx, ref, timeoutDependencyWait, true); err != nil {
		return err
	}

	ref = resource.NewReference(state.bootstrapNamespace, infra.HelmReleaseForgejo, resource.KindHelmRelease)
	if err := o.Flux.Ensure(ctx, ref, timeoutDeploymentWait, false); err != nil {
		return err
	}

	apiURL, err := o.Forgejo.APIURL(ctx, state.namespace)
	if err != nil {
		return err
	}

	if err = o.Forgejo.EnsureOrganization(
		ctx,
		state.namespace,
		state.bootstrapNamespace,
		apiURL,
		organizationPlatform,
	); err != nil {
		return err
	}

	if err = o.Forgejo.EnsureBootstrapCredentials(ctx, state.namespace, state.bootstrapNamespace); err != nil {
		return err
	}

	if err = o.configureRegistryAuth(ctx, environment); err != nil {
		return err
	}

	ref = resource.NewReference(state.namespace, infra.KustomizationTektonCatalog, resource.KindKustomization)
	if err = o.Flux.Ensure(ctx, ref, timeoutDeploymentWait, true); err != nil {
		return err
	}

	ref = resource.NewReference(state.bootstrapNamespace, infra.HelmRepositoryOciRegistry, resource.KindHelmRepository)
	if err = o.wait(ctx, ref, resource.ConditionExists, timeoutDependencyWait); err != nil {
		return err
	}

	pipelineReferences := []resource.Reference{
		resource.NewReference(infra.NamespaceTektonCatalog, infra.PipelineGoDocker, resource.KindPipeline),
		resource.NewReference(infra.NamespaceTektonCatalog, infra.PipelineHelmPublish, resource.KindPipeline),
	}

	for _, pipelineRef := range pipelineReferences {
		if err = o.wait(ctx, pipelineRef, resource.ConditionExists, timeoutDeploymentWait); err != nil {
			return err
		}
	}

	return nil
}

func (o Orchestrator) prepareForgejoDependents(ctx context.Context, state *deploymentState) error {
	provisioner := resource.NewReference(state.bootstrapNamespace, infra.HelmReleaseForgejoRegistryProvisioner, resource.KindHelmRelease)
	through := state.dependentSuspension.Plan.Through(provisioner)
	listener := resource.NewReference(state.bootstrapNamespace, infra.HelmReleaseGitEventListener, resource.KindHelmRelease)
	if err := validateForgejoSuspensions(state, through, listener); err != nil {
		return err
	}

	if err := o.runPipelineBatch(ctx, pipelineBatch{
		namespace:          state.namespace,
		bootstrapNamespace: state.bootstrapNamespace,
		organization:       organizationPlatform,
		entries: []pipelineBatchEntry{
			{
				repository: repositoryAppsForgejoRegistryProvisioner,
				manifest:   manifestForgejoRegistryProvisionerImage,
				label:      labelPrefixImage + manifestForgejoRegistryProvisionerImage,
			},
			{
				repository: repositoryChartsForgejoRegistryProvisioner,
				manifest:   manifestForgejoRegistryProvisionerChart,
				label:      labelPrefixChart + manifestForgejoRegistryProvisionerChart,
			},
			{
				repository: repositoryAppsGitEventListener,
				manifest:   manifestGitEventListenerImage,
				label:      labelPrefixImage + manifestGitEventListenerImage,
			},
			{
				repository: repositoryChartsGitEventListener,
				manifest:   manifestGitEventListenerChart,
				label:      labelPrefixChart + manifestGitEventListenerChart,
			},
		},
	}); err != nil {
		return err
	}
	if err := o.prepareRegistryProvisioner(ctx, state, provisioner, through); err != nil {
		return err
	}
	return o.prepareGitEventListener(ctx, state, listener)
}

func validateForgejoSuspensions(state *deploymentState, through []resource.Reference, listener resource.Reference) error {
	for _, ref := range through {
		if state.dependentSuspension.PreviouslySuspended(ref) {
			return fmt.Errorf("Cannot prepare registry provisioner: %s was already suspended", ref)
		}
	}
	if state.dependentSuspension.PreviouslySuspended(listener) {
		return fmt.Errorf("Cannot prepare git event listener: %s was already suspended", listener)
	}
	return nil
}

func (o Orchestrator) prepareRegistryProvisioner(
	ctx context.Context,
	state *deploymentState,
	provisioner resource.Reference,
	through []resource.Reference,
) error {
	if err := o.Flux.ResumeDependents(ctx, &state.dependentSuspension, through); err != nil {
		return err
	}

	ref := provisioner
	if err := o.Flux.Ensure(ctx, ref, timeoutDeploymentWait, false); err != nil {
		return err
	}

	ref = resource.NewReference(state.bootstrapNamespace, infra.ResourceRegistryCredentials, resource.KindForgejoRegistryCredentials)
	if err := o.wait(ctx, ref, resource.ConditionReady, timeoutDependencyWait); err != nil {
		return err
	}

	return o.verifyHandoff(ctx, state.bootstrapNamespace)
}

func (o Orchestrator) prepareGitEventListener(ctx context.Context, state *deploymentState, listener resource.Reference) error {
	if _, err := kubectl.Get(
		ctx,
		o.Runner, resource.KindHelmRelease, infra.HelmReleaseGitEventListener,
		kubectl.OptionNamespace, state.bootstrapNamespace,
	); err == nil {
		chart := state.bootstrapNamespace + "-" + infra.HelmReleaseGitEventListener
		ref := resource.NewReference(state.bootstrapNamespace, chart, resource.KindHelmChart)
		if err = o.wait(ctx, ref, resource.ConditionExists, timeoutChartWait); err != nil {
			return err
		}

		if err = (reconcile.Reconciler{Runner: o.Flux.Runner, Poll: o.Flux.Waiter.Poll}).ReconcileAndWait(ctx, ref, timeoutChartWait); err != nil {
			return err
		}
	}

	if err := o.Flux.ResumeDependents(ctx, &state.dependentSuspension, state.dependentSuspension.Plan.Ordered()); err != nil {
		return err
	}

	return o.Flux.Ensure(ctx, listener, timeoutDeploymentWait, true)
}

func (o Orchestrator) verifyHandoff(ctx context.Context, namespace string) error {
	raw, err := kubectl.Get(
		ctx,
		o.Runner, resource.KindSecret, infra.SecretForgejoDockerConfig,
		kubectl.OptionNamespace, namespace, kubectl.OptionOutput, kubectl.OutputJSON,
	)
	if err != nil {
		return err
	}

	var secret metav1.PartialObjectMetadata

	if err = json.Unmarshal([]byte(raw), &secret); err != nil {
		return err
	}

	managed := false
	for _, owner := range secret.OwnerReferences {
		if owner.Kind == string(resource.KindForgejoRegistryCredentials) &&
			owner.Name == infra.ResourceRegistryCredentials &&
			owner.Controller != nil &&
			*owner.Controller {
			managed = true
		}
	}

	if secret.Annotations[infra.AnnotationBootstrapNamespace] != "" || !managed {
		return fmt.Errorf(
			"%s did not take ownership of %s/%s",
			resource.KindForgejoRegistryCredentials,
			namespace,
			infra.SecretForgejoDockerConfig,
		)
	}

	return nil
}
