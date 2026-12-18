package provider

import (
	"context"
)

// LocalClusterProvider configures a local Kubernetes cluster node and registry trust.
type LocalClusterProvider interface {
	Configure(ctx context.Context) error
	ConfigureRegistryAuth(ctx context.Context) error
}
