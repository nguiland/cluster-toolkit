package resource

type Kind string

const (
	KindBucket                     Kind = "Bucket"
	KindConfigMap                  Kind = "ConfigMap"
	KindForgejoRegistryCredentials Kind = "ForgejoRegistryCredentials"
	KindGitRepository              Kind = "GitRepository"
	KindHelmChart                  Kind = "HelmChart"
	KindHelmRelease                Kind = "HelmRelease"
	KindHelmRepository             Kind = "HelmRepository"
	KindKustomization              Kind = "Kustomization"
	KindOCIRepository              Kind = "OCIRepository"
	KindPipelineRun                Kind = "PipelineRun"
	KindSecret                     Kind = "Secret"
	KindService                    Kind = "Service"
)
