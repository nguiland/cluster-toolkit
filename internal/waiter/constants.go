package waiter

import "time"

const (
	timeoutDefaultWait  = 10 * time.Minute
	DefaultPollInterval = 2 * time.Second
)

const (
	conditionReady     = "Ready"
	conditionSucceeded = "Succeeded"
)

const (
	reasonArtifactFailed   = "ArtifactFailed"
	reasonChartPullFailed  = "ChartPullFailed"
	reasonCrashLoopBackOff = "CrashLoopBackOff"
	reasonContainerError   = "Error"
)

const (
	FormatWaitMessage      = "Waiting for %s/%s %s in namespace %s"
	FormatWaitDetail       = "waiting %s in namespace %s"
	FormatUnknownCondition = "for %s"
)
