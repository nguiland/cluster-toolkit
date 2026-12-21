package deploy

import "github.com/nguiland/cluster-toolkit/internal/infra"

const (
	// Pipeline manifests.
	forgejoRegistryProvisionerImageManifest = infra.PipelineGoDocker + "/forgejo-registry-provisioner.yaml"
	forgejoRegistryProvisionerChartManifest = infra.PipelineHelmPublish + "/forgejo-registry-provisioner.yaml"
	gitEventListenerImageManifest           = infra.PipelineGoDocker + "/git-event-listener.yaml"
	gitEventListenerChartManifest           = infra.PipelineHelmPublish + "/git-event-listener.yaml"

	// Pipeline label prefixes.
	labelPrefixImage = "image: "
	labelPrefixChart = "chart: "

	// Repository names.
	forgejoRegistryProvisionerImageRepository = "apps-forgejo-registry-provisioner"
	forgejoRegistryProvisionerChartRepository = "charts-forgejo-registry-provisioner"
	gitEventListenerImageRepository           = "apps-git-event-listener"
	gitEventListenerChartRepository           = "charts-git-event-listener"

	// Forgejo organization and ownership metadata.
	platformOrganization                = "platform"
	forgejoBootstrapNamespaceAnnotation = "registry.nguiland.org/bootstrap-namespace"

	// Timeouts.
	dependencyWaitTimeout = "10m"
	deploymentWaitTimeout = "15m"
	chartWaitTimeout      = "1m"
)
