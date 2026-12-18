package waiter

import (
	"fmt"
	"testing"

	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func TestWaitMessage_ConditionIsProvided_ReturnMessage(t *testing.T) {
	ref := resource.NewReference(
		infra.NamespacePlatform,
		infra.PipelineGoDocker,
		resource.TypePipelineRun,
	)

	got := waitMessage(ref, resource.ConditionSucceeded)
	want := fmt.Sprintf(
		FormatWaitMessage,
		resource.TypePipelineRun,
		infra.PipelineGoDocker,
		resource.DescriptionToSucceed,
		infra.NamespacePlatform,
	)

	if got != want {
		t.Errorf("waitMessage() = %q, want %q", got, want)
	}
}

func TestWaitDetail_ConditionIsProvided_ReturnMessage(t *testing.T) {
	got := waitDetail(resource.ConditionSucceeded, infra.NamespacePlatform)
	want := fmt.Sprintf(
		FormatWaitDetail,
		resource.DescriptionToSucceed,
		infra.NamespacePlatform,
	)

	if got != want {
		t.Errorf("waitDetail() = %q, want %q", got, want)
	}
}

func TestWaitDescription_ConditionIsProvided_ReturnDescription(t *testing.T) {
	const customCondition = "condition=custom"
	tests := map[string]string{
		resource.ConditionExists:    resource.DescriptionToExist,
		resource.ConditionReady:     resource.DescriptionToBeReady,
		resource.ConditionSucceeded: resource.DescriptionToSucceed,
		resource.ConditionAvailable: resource.DescriptionToBeAvailable,
		customCondition:             fmt.Sprintf(FormatUnknownCondition, customCondition),
	}

	for condition, want := range tests {
		t.Run(condition, func(t *testing.T) {
			if got := waitDescription(condition); got != want {
				t.Errorf("waitDescription(%q) = %q, want %q", condition, got, want)
			}
		})
	}
}
