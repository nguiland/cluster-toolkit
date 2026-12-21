package deploy

type pipelinePair struct {
	namespace                 string
	bootstrapNamespace        string
	organization              string
	imageRepository           string
	chartRepository           string
	imageManifestRelativePath string
	chartManifestRelativePath string
}
