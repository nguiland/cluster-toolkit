package dependencies

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func TestWaitLevels_MultipleLevelsContainIndependentDependencies_LimitParallelismAndRespectOrder(t *testing.T) {
	var first []resource.Reference
	for i := range concurrencyDependencyWait + 1 {
		first = append(first, resource.NewReference("local", fmt.Sprint(i), resource.KindSecret))
	}
	last := resource.NewReference("local", "dependent", resource.KindSecret)
	started := make(chan resource.Reference, len(first)+1)
	unblock := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- waitLevels(context.Background(), [][]resource.Reference{first, {last}}, func(_ context.Context, ref resource.Reference) error {
			started <- ref
			<-unblock
			return nil
		})
	}()
	defer close(unblock)

	for range concurrencyDependencyWait {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("parallel waits did not start")
		}
	}
	select {
	case ref := <-started:
		t.Fatalf("wait started beyond concurrency limit: %s", ref)
	case <-time.After(50 * time.Millisecond):
	}
	for range concurrencyDependencyWait {
		unblock <- struct{}{}
	}
	select {
	case ref := <-started:
		if ref != first[len(first)-1] {
			t.Fatalf("started %s before preceding level completed", ref)
		}
	case <-time.After(time.Second):
		t.Fatal("remaining prerequisite did not start")
	}
	unblock <- struct{}{}
	select {
	case ref := <-started:
		if ref != last {
			t.Fatalf("started %s, want %s", ref, last)
		}
	case <-time.After(time.Second):
		t.Fatal("dependent did not start")
	}
	unblock <- struct{}{}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestWaitLevels_OneWaitFails_CancelPeersAndStopFollowingLevels(t *testing.T) {
	blocked := resource.NewReference("local", "blocked", resource.KindSecret)
	failing := resource.NewReference("local", "failing", resource.KindSecret)
	next := resource.NewReference("local", "next", resource.KindSecret)
	started := make(chan struct{})
	failure := errors.New("failure")
	var nextStarted atomic.Bool
	err := waitLevels(context.Background(), [][]resource.Reference{{blocked, failing}, {next}},
		func(ctx context.Context, ref resource.Reference) error {
			switch ref {
			case blocked:
				close(started)
				<-ctx.Done()
				return ctx.Err()
			case failing:
				<-started
				return failure
			default:
				nextStarted.Store(true)
				return nil
			}
		})
	if !errors.Is(err, failure) || nextStarted.Load() {
		t.Fatalf("error = %v, later level started = %v", err, nextStarted.Load())
	}
}
