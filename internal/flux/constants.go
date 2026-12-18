package flux

import "time"

const (
	optionalDiscoveryTimeout = "1m"

	suspendFieldJSONPath = "jsonpath={.spec.suspend}"
	mergePatchType       = "merge"
)

const defaultPollInterval = 2 * time.Second
