package pipeline

import "time"

const (
	manifestDirectory      = "pipelineruns"
	manifestTempPattern    = "nguiland-pipelinerun-*.yaml"
	pipelineRunWaitTimeout = "1h"
)

const pipelinePollInterval = 2 * time.Second
