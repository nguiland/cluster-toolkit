package deploy

import (
	"context"

	"github.com/nguiland/cluster-toolkit/internal/resource"
	"github.com/nguiland/cluster-toolkit/internal/waiter"
)

func (o Orchestrator) wait(ctx context.Context, ref resource.Reference, condition, timeout string) error {
	return (waiter.ResourceWaiter{Runner: o.Runner}).Wait(ctx, ref, condition, timeout)
}
