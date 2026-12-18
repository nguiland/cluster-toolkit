package resource

type Type string

const (
	TypeConfigMap                  Type = "configmap"
	TypeDeployment                 Type = "deployment"
	TypeForgejoRegistryCredentials Type = "forgejoregistrycredentials"
	TypeGitRepository              Type = "gitrepository"
	TypeHelmChart                  Type = "helmchart"
	TypeHelmRelease                Type = "helmrelease"
	TypeHelmRepository             Type = "helmrepository"
	TypeKustomization              Type = "kustomization"
	TypeNamespace                  Type = "namespace"
	TypeNode                       Type = "node"
	TypePipelineRun                Type = "pipelinerun"
	TypePipeline                   Type = "pipeline"
	TypeSecret                     Type = "secret"
	TypeService                    Type = "service"
	TypeServiceAccount             Type = "serviceaccount"
	TypeStatefulset                Type = "statefulset"
	TypeStorageclass               Type = "storageclass"
)
