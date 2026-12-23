package waiter

import (
	"fmt"

	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func waitMessage(ref resource.Reference, condition string) string {
	description := waitDescription(condition)
	return fmt.Sprintf(
		FormatWaitMessage,
		ref.Kind.Lower(),
		ref.Name,
		description,
		ref.Namespace,
	)
}

func waitDetail(condition, namespace string) string {
	description := waitDescription(condition)
	return fmt.Sprintf(
		FormatWaitDetail,
		description,
		namespace,
	)
}

func waitDescription(condition string) string {
	switch condition {
	case resource.ConditionExists:
		return resource.DescriptionToExist

	case resource.ConditionAvailable:
		return resource.DescriptionToBeAvailable

	case resource.ConditionReady:
		return resource.DescriptionToBeReady

	case resource.ConditionSucceeded:
		return resource.DescriptionToSucceed

	default:
		return fmt.Sprintf(FormatUnknownCondition, condition)
	}
}
