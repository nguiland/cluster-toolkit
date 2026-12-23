package system

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
	"github.com/nguiland/cluster-toolkit/internal/toolname"
)

const delayTeardown = 2 * time.Second

func Teardown(ctx context.Context, runner execx.Runner) error {
	if !confirmTeardown() {
		logx.Info("Teardown aborted")
		return nil
	}

	uninstallFlux(ctx, runner)
	scaleWorkloadsDown(ctx, runner)
	time.Sleep(delayTeardown)

	removeKyvernoConversionWebhooks(ctx, runner)
	removeWebhooks(ctx, runner)
	removeCRDs(ctx, runner)
	removeNamespaces(ctx, runner)

	return nil
}

func confirmTeardown() bool {
	fmt.Fprint(
		logx.TerminalWriter(os.Stdout),
		"This will destructively remove Flux and associated infrastructure. Continue? [y/N] ",
	)

	var answer string
	fmt.Scanln(&answer)

	return answer == "y" || answer == "Y" || answer == "yes" || answer == "YES"
}

func uninstallFlux(ctx context.Context, runner execx.Runner) {
	exists, err := namespaceExists(ctx, runner, infra.NamespaceFluxSystem)
	if err != nil {
		logx.Warn(fmt.Sprintf("Unable to check %s/%s: %v", resource.KindNamespace.Lower(), infra.NamespaceFluxSystem, err))
		return
	}

	if !exists {
		logx.Info(fmt.Sprintf("Skipping Flux uninstall: %s/%s does not exist", resource.KindNamespace.Lower(), infra.NamespaceFluxSystem))
		return
	}

	if err := runner.Run(
		ctx,
		toolname.Flux, "uninstall",
		kubectl.OptionNamespace, infra.NamespaceFluxSystem,
		"--silent",
	); err != nil {
		logx.Warn(fmt.Sprintf("Flux uninstall failed: %v", err))
	}
}

func scaleWorkloadsDown(ctx context.Context, runner execx.Runner) {
	namespaces, err := listResources(
		ctx,
		runner,
		resource.KindNamespace,
		"",
	)
	if err != nil {
		logx.Warn(fmt.Sprintf("Unable to list namespaces: %v", err))
		return
	}

	for _, namespace := range namespaces {
		namespace = strings.TrimPrefix(namespace, "namespace/")

		for _, kind := range []resource.Kind{
			resource.KindDeployment,
			resource.KindStatefulSet,
		} {
			workloads, err := listResources(ctx, runner, kind, namespace)
			if err != nil {
				logx.Warn(fmt.Sprintf(
					"Unable to list %s in %s/%s: %v",
					kind.Lower(),
					resource.KindNamespace.Lower(),
					namespace,
					err,
				))
				continue
			}

			if len(workloads) == 0 {
				continue
			}

			if err := kubectl.Scale(
				ctx,
				runner, kind,
				"--all",
				"--replicas=0",
				kubectl.OptionNamespace, namespace,
			); err != nil {
				logx.Warn(fmt.Sprintf(
					"Unable to scale %s in %s/%s: %v",
					kind.Lower(),
					resource.KindNamespace.Lower(),
					namespace,
					err,
				))
			}
		}
	}
}

func removeKyvernoConversionWebhooks(ctx context.Context, runner execx.Runner) {
	crds, _ := kubectl.Get(ctx, runner, "crds", kubectl.OptionOutput, kubectl.OutputName)

	for crd := range strings.FieldsSeq(crds) {
		if strings.Contains(crd, "kyverno.io") {
			_ = kubectl.Patch(
				ctx,
				runner, crd,
				"--type=json",
				"-p", `[{"op":"replace","path":"/spec/conversion/strategy","value":"None"}]`,
			)
		}
	}
}

func removeWebhooks(ctx context.Context, runner execx.Runner) {
	for _, kind := range []resource.Kind{
		"validatingwebhookconfigurations",
		"mutatingwebhookconfigurations",
	} {
		webhooks, err := listResources(ctx, runner, kind, "")
		if err != nil {
			logx.Warn(fmt.Sprintf("Unable to list %s: %v", kind, err))
			continue
		}

		if len(webhooks) == 0 {
			continue
		}

		if err := kubectl.Delete(ctx, runner, webhooks...); err != nil {
			logx.Warn(fmt.Sprintf("Unable to delete %s: %v", kind, err))
		}
	}
}

func removeCRDs(ctx context.Context, runner execx.Runner) {
	crds, _ := kubectl.Get(ctx, runner, "crds", kubectl.OptionOutput, kubectl.OutputName)

	for crd := range strings.FieldsSeq(crds) {
		_ = kubectl.Delete(ctx, runner, crd, "--timeout=10s")
	}
}

func removeNamespaces(ctx context.Context, runner execx.Runner) {
	for _, namespace := range []string{
		infra.NamespaceKyverno,
		infra.NamespaceTektonPipelines,
		infra.NamespaceTektonDashboard,
		infra.NamespaceTektonResolvers,
		infra.NamespaceFluxSystem,
	} {
		exists, err := namespaceExists(ctx, runner, namespace)
		if err != nil {
			logx.Warn(fmt.Sprintf("Unable to check namespace/%s: %v", namespace, err))
			continue
		}

		if !exists {
			continue
		}

		_ = kubectl.Delete(
			ctx,
			runner, resource.KindNamespace.Lower(), namespace,
			"--wait=false",
		)

		_ = kubectl.Patch(
			ctx,
			runner, resource.KindNamespace.Lower(), namespace,
			"-p", `{"spec":{"finalizers":[]}}`,
			"--type=merge",
		)
	}
}

func listResources(
	ctx context.Context,
	runner execx.Runner,
	kind resource.Kind,
	namespace string,
) ([]string, error) {
	var args []string

	if namespace != "" {
		args = append(args, kubectl.OptionNamespace, namespace)
	}

	args = append(args, kubectl.OptionOutput, kubectl.OutputName)

	output, err := kubectl.Get(ctx, runner, kind, args...)
	if err != nil {
		return nil, err
	}

	return strings.Fields(output), nil
}

func namespaceExists(ctx context.Context, runner execx.Runner, namespace string) (bool, error) {
	output, err := kubectl.Get(
		ctx,
		runner, resource.KindNamespace, namespace,
		kubectl.OptionIgnoreNotFound,
		kubectl.OptionOutput, kubectl.OutputName,
	)
	if err != nil {
		return false, err
	}

	return strings.TrimSpace(output) != "", nil
}
