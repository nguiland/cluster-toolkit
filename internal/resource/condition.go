package resource

type Condition struct {
	Type   string `json:"type"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

const (
	conditionEqual     = "condition="
	ConditionExists    = "exists"
	ConditionAvailable = conditionEqual + "Available"
	ConditionReady     = conditionEqual + "Ready"
	ConditionSucceeded = conditionEqual + "Succeeded"
)

const (
	DescriptionToExist       = "to exist"
	DescriptionToBeAvailable = "to be available"
	DescriptionToBeReady     = "to be ready"
	DescriptionToSucceed     = "to succeed"
)
