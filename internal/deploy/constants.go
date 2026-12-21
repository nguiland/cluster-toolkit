package deploy

import "github.com/nguiland/cluster-toolkit/internal/infra"

const (
	// Pipeline manifests.
	manifestForgejoRegistryProvisionerImage = infra.PipelineGoDocker + "/forgejo-registry-provisioner.yaml"
	manifestForgejoRegistryProvisionerChart = infra.PipelineHelmPublish + "/forgejo-registry-provisioner.yaml"
	manifestGitEventListenerImage           = infra.PipelineGoDocker + "/git-event-listener.yaml"
	manifestGitEventListenerChart           = infra.PipelineHelmPublish + "/git-event-listener.yaml"

	// Pipeline label prefixes.
	labelPrefixImage = "image: "
	labelPrefixChart = "chart: "

	// Repository names.
	repositoryAppsForgejoRegistryProvisioner   = "apps-forgejo-registry-provisioner"
	repositoryChartsForgejoRegistryProvisioner = "charts-forgejo-registry-provisioner"
	repositoryAppsGitEventListener             = "apps-git-event-listener"
	repositoryChartsGitEventListener           = "charts-git-event-listener"

	// Forgejo organization.
	organizationPlatform = "platform"

	// Timeouts.
	timeoutDependencyWait = "10m"
	timeoutDeploymentWait = "15m"
	timeoutChartWait      = "1m"
)
