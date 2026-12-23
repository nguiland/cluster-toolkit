package resource

import "strings"

type Kind string

const (
	KindBucket                     Kind = "Bucket"
	KindConfigMap                  Kind = "ConfigMap"
	KindDeployment                 Kind = "Deployment"
	KindForgejoRegistryCredentials Kind = "ForgejoRegistryCredentials"
	KindGitRepository              Kind = "GitRepository"
	KindHelmChart                  Kind = "HelmChart"
	KindHelmRelease                Kind = "HelmRelease"
	KindHelmRepository             Kind = "HelmRepository"
	KindKustomization              Kind = "Kustomization"
	KindNamespace                  Kind = "Namespace"
	KindNode                       Kind = "Node"
	KindOCIRepository              Kind = "OCIRepository"
	KindPipeline                   Kind = "Pipeline"
	KindPipelineRun                Kind = "PipelineRun"
	KindSecret                     Kind = "Secret"
	KindService                    Kind = "Service"
	KindServiceAccount             Kind = "ServiceAccount"
	KindStatefulSet                Kind = "StatefulSet"
	KindStorageClass               Kind = "StorageClass"
)

func (k Kind) Lower() string {
	return strings.ToLower(string(k))
}
