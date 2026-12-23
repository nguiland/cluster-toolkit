package dependencies

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/nguiland/cluster-toolkit/internal/resource"
)

const concurrencyDependencyWait = 4

func waitLevels(
	ctx context.Context,
	levels [][]resource.Reference,
	wait func(context.Context, resource.Reference) error,
) error {
	for _, level := range levels {
		if err := waitLevel(ctx, level, wait); err != nil {
			return err
		}
	}
	return nil
}

func waitLevel(
	ctx context.Context,
	level []resource.Reference,
	wait func(context.Context, resource.Reference) error,
) error {
	for start := 0; start < len(level); start += concurrencyDependencyWait {
		end := min(start+concurrencyDependencyWait, len(level))
		if err := waitBatch(ctx, level[start:end], wait); err != nil {
			return err
		}
	}
	return nil
}

func waitBatch(
	ctx context.Context,
	refs []resource.Reference,
	wait func(context.Context, resource.Reference) error,
) error {
	groupCtx, cancel := context.WithCancel(ctx)
	errs := make([]error, len(refs))
	var workers sync.WaitGroup
	for i, ref := range refs {
		workers.Add(1)
		go func(i int, ref resource.Reference) {
			defer workers.Done()
			if err := wait(groupCtx, ref); err != nil {
				errs[i] = fmt.Errorf("Unable to wait for dependency %s: %w", ref, err)
				cancel()
			}
		}(i, ref)
	}
	workers.Wait()
	cancel()
	return batchError(errs)
}

func batchError(errs []error) error {
	for _, err := range errs {
		if err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
	}
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}
