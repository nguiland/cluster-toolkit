package resource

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
