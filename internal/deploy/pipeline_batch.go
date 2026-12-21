package deploy

type pipelineBatch struct {
	namespace          string
	bootstrapNamespace string
	organization       string
	entries            []pipelineBatchEntry
}

type pipelineBatchEntry struct {
	repository string
	manifest   string
	label      string
}
