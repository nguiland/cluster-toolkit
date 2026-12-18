package flux

import (
	"context"

	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
	"github.com/nguiland/cluster-toolkit/internal/waiter"
)

type Client struct {
	Runner execx.Runner
	Waiter waiter.ResourceWaiter
}

func New(runner execx.Runner) Client {
	return Client{
		Runner: runner,
		Waiter: waiter.ResourceWaiter{
			Runner: runner,
			Poll:   defaultPollInterval,
		},
	}
}

func (c Client) Wait(ctx context.Context, ref resource.Reference, timeout string) error {
	return c.Waiter.Wait(ctx, ref, resource.ConditionReady, timeout)
}

func (c Client) Ensure(ctx context.Context, ref resource.Reference, timeout string, optional bool) error {
	if optional {
		if _, err := kubectl.Get(
			ctx, c.Runner, string(ref.Type), ref.Name, kubectl.OptionNamespace, ref.Namespace,
		); err != nil {
			if err = c.Waiter.Wait(ctx, ref, resource.ConditionExists, optionalDiscoveryTimeout); err != nil {
				logx.Info(
					"Optional " + string(ref.Type) + "/" + ref.Name +
						" was not found in namespace " + ref.Namespace + "; skipping",
				)
				return nil
			}
		}
	} else if err := c.Waiter.Wait(ctx, ref, resource.ConditionExists, timeout); err != nil {
		return err
	}

	if err := c.Reconcile(ctx, ref); err != nil {
		return err
	}

	return c.Wait(ctx, ref, timeout)
}
