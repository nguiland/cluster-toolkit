package resource

type Kind string

const (
	KindForgejoRegistryCredentials Kind = "ForgejoRegistryCredentials"
	KindPipelineRun                Kind = "PipelineRun"
	KindSecret                     Kind = "Secret"
	KindService                    Kind = "Service"
)
