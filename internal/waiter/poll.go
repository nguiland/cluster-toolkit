package waiter

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nguiland/cluster-toolkit/internal/logx"
)

var errPollTimedOut = errors.New("Timed out waiting")

func parseTimeout(s string) time.Duration {
	d, err := time.ParseDuration(s)
	if err != nil {
		return defaultWaitTimeout
	}
	return d
}

// Track runs fn while reporting task state to any shared Monitor attached to ctx.
func Track(
	ctx context.Context,
	taskName string,
	message string,
	detail string,
	fn func(context.Context) error,
) (err error) {
	if monitor := MonitorFromContext(ctx); monitor != nil {
		monitor.Begin(taskName, detail)
		defer func() {
			monitor.Complete(taskName, err)
		}()
	}

	if message != "" {
		logx.Info(message)
	}

	return fn(ctx)
}

// PollCondition polls check until it returns true, ctx is cancelled, timeout elapses,
// or check returns a non-nil error.
func PollCondition(
	ctx context.Context,
	taskName string,
	message string,
	detail string,
	timeout string,
	poll time.Duration,
	check func(context.Context) (bool, error),
) error {
	if poll <= 0 {
		poll = defaultPollInterval
	}

	return Track(ctx, taskName, message, detail, func(ctx context.Context) error {
		deadline := time.NewTimer(parseTimeout(timeout))
		defer deadline.Stop()

		ticker := time.NewTicker(poll)
		defer ticker.Stop()

		for {
			ok, err := check(ctx)
			if err != nil {
				return err
			}
			if ok {
				return nil
			}

			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-deadline.C:
				return fmt.Errorf("%w for %s", errPollTimedOut, taskName)
			case <-ticker.C:
			}
		}
	})
}
