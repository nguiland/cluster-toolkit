package deploy

import "github.com/nguiland/cluster-toolkit/internal/flux"

type deploymentState struct {
	namespace           string
	bootstrapNamespace  string
	dependentSuspension flux.DependentSuspension
}
