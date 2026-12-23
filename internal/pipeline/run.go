package pipeline

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"

	"github.com/nguiland/cluster-toolkit/internal/resource"
	"github.com/nguiland/cluster-toolkit/internal/waiter"

	"k8s.io/apimachinery/pkg/types"
)

type Request struct {
	Namespace            string
	BootstrapNamespace   string
	ManifestRelativePath string
	Organization         string
	Label                string
}

type runResult struct {
	name string
	err  error
}

func (r Runner) RunMany(ctx context.Context, requests []Request) error {
	if len(requests) == 0 {
		return nil
	}

	m := waiter.MonitorFromContext(ctx)

	if m == nil && r.MonitorEnabled {
		m = waiter.NewMonitor(true)
		defer m.Close()

		ctx = waiter.WithMonitor(ctx, m)
	}

	ch := make(chan runResult, len(requests))

	var wg sync.WaitGroup

	for _, q := range requests {
		wg.Add(1)

		go func(q Request) {
			defer wg.Done()

			ch <- r.runRequest(ctx, q, m)
		}(q)
	}

	wg.Wait()
	close(ch)

	var failures []error

	for result := range ch {
		if result.err != nil {
			failures = append(
				failures,
				fmt.Errorf("%s: %w", result.name, result.err),
			)
		}
	}

	if len(failures) > 0 {
		return fmt.Errorf(
			"%s task(s) failed: %w",
			resource.KindPipelineRun.Lower(),
			errors.Join(failures...),
		)
	}

	return nil
}

func (r Runner) runRequest(
	ctx context.Context,
	request Request,
	monitor *waiter.Monitor,
) runResult {
	label := request.Label
	if label == "" {
		label = filepath.Base(request.ManifestRelativePath)
	}

	if monitor != nil {
		monitor.Begin(label, fmt.Sprintf("creating %s", resource.KindPipelineRun))
	}

	name, err := r.Start(
		ctx,
		request.Namespace,
		request.BootstrapNamespace,
		request.ManifestRelativePath,
		request.Organization,
	)

	if err != nil {
		if monitor != nil {
			monitor.Complete(label, err)
		}

		return runResult{name: label, err: err}
	}

	if monitor != nil {
		monitor.Update(label, "waiting for "+name)
	}

	key := types.NamespacedName{
		Namespace: request.BootstrapNamespace,
		Name:      name,
	}

	err = r.WaitTask(ctx, key, label)

	if monitor != nil {
		monitor.Complete(label, err)
	}

	return runResult{name: label, err: err}
}

func (r Runner) Run(
	ctx context.Context,
	namespace string,
	bootstrapNamespace string,
	manifestRelativePath string,
	organization string,
) error {
	return r.RunMany(ctx, []Request{
		{
			Namespace:            namespace,
			BootstrapNamespace:   bootstrapNamespace,
			ManifestRelativePath: manifestRelativePath,
			Organization:         organization,
		},
	})
}
