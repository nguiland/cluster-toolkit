package dockerdesktop

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/provider"
	"github.com/nguiland/cluster-toolkit/internal/resource"
	"github.com/nguiland/cluster-toolkit/internal/toolname"
	"github.com/nguiland/cluster-toolkit/internal/waiter"
)

func (d DockerDesktop) waitForRegistryPrerequisites(ctx context.Context) error {
	w := waiter.ResourceWaiter{
		Runner: d.Runner,
		Poll:   provider.IntervalPoll,
	}

	refs := []resource.Reference{
		resource.NewReference(
			infra.NamespaceLocal,
			infra.KustomizationCommon,
			resource.TypeKustomization,
		),
		resource.NewReference(
			infra.NamespaceCertManager,
			infra.SecretRootCAPublic,
			resource.TypeSecret,
		),
		resource.NewReference(
			infra.NamespaceKubeSystem,
			infra.ServiceKubeDNS,
			resource.TypeService,
		),
	}

	for _, ref := range refs {
		condition := resource.ConditionExists
		if ref.Type == resource.TypeKustomization {
			condition = resource.ConditionReady
		}

		if err := w.Wait(
			ctx,
			ref,
			condition,
			provider.TimeoutResourceReady,
		); err != nil {
			return err
		}
	}

	return nil
}

func (d DockerDesktop) coreDNSCorefile(ctx context.Context) (string, error) {
	return kubectl.Get(
		ctx,
		d.Runner,
		resource.TypeConfigMap,
		infra.ConfigMapCoreDNS,
		kubectl.OptionNamespace,
		infra.NamespaceKubeSystem,
		kubectl.OptionOutput,
		provider.JSONPathDataCorefile,
	)
}

func containsCoreDNSRewrite(core string) bool {
	return strings.Contains(core, rewriteCoreDNS)
}

func (d DockerDesktop) nodeDNSUpstream(ctx context.Context) (string, error) {
	upstream, err := kubectl.Get(
		ctx,
		d.Runner,
		resource.TypeConfigMap,
		infra.ConfigMapLocalDNS,
		kubectl.OptionNamespace,
		infra.NamespaceLocal,
		kubectl.OptionOutput,
		provider.JSONPathDataLocalDNS,
	)
	if err != nil {
		upstream, err = d.Runner.Output(
			ctx,
			toolname.Docker,
			"exec",
			"-i",
			d.Node,
			"sh",
			"-ec",
			scriptDNSFallback,
		)
		if err != nil {
			return "", err
		}
	}

	servers := strings.Fields(upstream)
	if len(servers) == 0 {
		return "", fmt.Errorf("Docker Desktop node has no DNS upstream")
	}

	for _, server := range servers {
		if net.ParseIP(server) == nil {
			return "", fmt.Errorf(
				"Docker Desktop node has an invalid DNS upstream %q",
				server,
			)
		}
	}

	return strings.Join(servers, " "), nil
}

func (d DockerDesktop) clusterDNS(
	ctx context.Context,
	upstream string,
) (string, error) {
	clusterDNS, err := kubectl.Get(
		ctx,
		d.Runner,
		resource.TypeService,
		infra.ServiceKubeDNS,
		kubectl.OptionNamespace,
		infra.NamespaceKubeSystem,
		kubectl.OptionOutput,
		provider.JSONPathSpecClusterIP,
	)
	if err != nil {
		return "", err
	}

	if net.ParseIP(clusterDNS) == nil {
		return "", fmt.Errorf(
			"%s/%s has an invalid ClusterIP %q",
			infra.NamespaceKubeSystem,
			infra.ServiceKubeDNS,
			clusterDNS,
		)
	}

	if slices.Contains(strings.Fields(upstream), clusterDNS) {
		return "", fmt.Errorf(
			"Node already uses %s; the original DNS upstream is unavailable",
			infra.ServiceKubeDNS,
		)
	}

	return clusterDNS, nil
}

func (d DockerDesktop) ensureCoreDNSForward(
	ctx context.Context,
	core, upstream string,
) error {
	forward := prefixCoreDNSForward + upstream + " {"
	if strings.Contains(core, forward) {
		return nil
	}

	logx.Info("Publishing the Docker Desktop node's DNS upstream for CoreDNS")

	yaml, err := kubectl.Create(
		ctx,
		d.Runner,
		string(resource.TypeConfigMap),
		infra.ConfigMapLocalDNS,
		kubectl.OptionNamespace, infra.NamespaceLocal,
		kubectl.OptionFromLiteral+"="+provider.KeyLocalDNS+"="+upstream,
		kubectl.OptionDryRun+"=client",
		kubectl.OptionOutput, kubectl.OutputYAML,
	)
	if err != nil {
		return err
	}

	if err := kubectl.ApplyQuietStdout(
		ctx,
		d.Runner,
		[]byte(yaml),
		kubectl.OptionFilename,
		"-",
	); err != nil {
		return err
	}

	patch := fmt.Sprintf(
		`{"metadata":{"annotations":{"%s":"%d"}}}`,
		infra.AnnotationToolkitRequestedAt,
		time.Now().Unix(),
	)

	if err := kubectl.PatchQuietStdout(
		ctx,
		d.Runner,
		resource.TypeKustomization,
		infra.KustomizationCommon,
		kubectl.OptionNamespace,
		infra.NamespaceLocal,
		"--type",
		"merge",
		"-p",
		patch,
	); err != nil {
		return err
	}

	if err := waitCoreDNS(ctx, d.Runner, forward); err != nil {
		return err
	}

	logx.Info("Restarting CoreDNS to apply the updated forwarding configuration")

	deployment := fmt.Sprintf("%s/%s", resource.TypeDeployment, infra.DeploymentCoreDNS)
	if err := kubectl.RolloutQuietStdout(
		ctx,
		d.Runner,
		"restart",
		deployment,
		kubectl.OptionNamespace,
		infra.NamespaceKubeSystem,
	); err != nil {
		return err
	}

	return waiter.Track(
		ctx,
		fmt.Sprintf("%s/%s/%s", infra.NamespaceKubeSystem, resource.TypeDeployment, infra.DeploymentCoreDNS),
		fmt.Sprintf(
			"Waiting for %s/%s rollout in namespace %s",
			resource.TypeDeployment,
			infra.DeploymentCoreDNS,
			infra.NamespaceKubeSystem,
		),
		fmt.Sprintf(
			"waiting for rollout in namespace %s",
			infra.NamespaceKubeSystem,
		),
		func(ctx context.Context) error {
			return kubectl.RolloutQuietStdout(
				ctx,
				d.Runner,
				"status",
				deployment,
				kubectl.OptionNamespace,
				infra.NamespaceKubeSystem,
				"--timeout="+provider.TimeoutRollout,
			)
		},
	)
}

func (d DockerDesktop) configureNodeDNS(
	ctx context.Context,
	clusterDNS string,
) error {
	return d.Runner.Run(
		ctx,
		toolname.Docker,
		"exec",
		d.Node,
		"sh",
		"-ec",
		scriptSetDNS,
		"sh",
		clusterDNS,
	)
}

func waitCoreDNS(
	ctx context.Context,
	r execx.Runner,
	expected string,
) error {
	return waiter.PollCondition(
		ctx,
		fmt.Sprintf(
			"%s/configmap/%s",
			infra.NamespaceKubeSystem,
			infra.ConfigMapCoreDNS,
		),
		"Waiting for CoreDNS to use the Docker Desktop node's DNS upstream",
		fmt.Sprintf(
			"waiting for DNS forward rule in namespace %s",
			infra.NamespaceKubeSystem,
		),
		provider.TimeoutCoreDNSWait,
		provider.IntervalPoll,
		func(ctx context.Context) (bool, error) {
			core, err := kubectl.Get(
				ctx,
				r,
				resource.TypeConfigMap,
				infra.ConfigMapCoreDNS,
				kubectl.OptionNamespace,
				infra.NamespaceKubeSystem,
				kubectl.OptionOutput,
				provider.JSONPathDataCorefile,
			)
			return err == nil && strings.Contains(core, expected), nil
		},
	)
}
