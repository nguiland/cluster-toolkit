package pipeline

import "time"

const (
	directoryManifest      = "pipelineruns"
	patternManifestTemp    = "nguiland-pipelinerun-*.yaml"
	timeoutPipelineRunWait = "1h"
)

const intervalPipelinePoll = 2 * time.Second
