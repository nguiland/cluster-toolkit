package system

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
	"github.com/nguiland/cluster-toolkit/internal/tooling"
	"github.com/nguiland/cluster-toolkit/internal/toolname"
)

const (
	flannelPodNetworkCIDR = "10.244.0.0/16"

	csiDriverVersion = "v1.17.1"
	csiDriverBaseURL = "https://raw.githubusercontent.com/kubernetes-csi/csi-driver-host-path/"

	csiHostPathDriverInfo = "/deploy/kubernetes-1.30/hostpath/csi-hostpath-driverinfo.yaml"
	csiHostPathPlugin     = "/deploy/kubernetes-1.30/hostpath/csi-hostpath-plugin.yaml"
	csiHostPathTesting    = "/deploy/kubernetes-1.30/hostpath/csi-hostpath-testing.yaml"
	csiStorageClass       = "/examples/csi-storageclass.yaml"

	csiHostPathPluginStatefulSet = "csi-hostpathplugin"
	csiHostPathSocatStatefulSet  = "csi-hostpath-socat"

	csiStorageClassName = "csi-hostpath-sc"

	kubeConfigFile = "config"

	clusterRestartDelay = 5 * time.Second
)

func ResetKubeadm(ctx context.Context, runner execx.Runner) error {
	if err := tooling.CheckKubeadmVersion(ctx); err != nil {
		return err
	}
	home, err := kubeConfigDir()
	if err != nil {
		return err
	}

	if err := resetCluster(ctx, runner, home); err != nil {
		return err
	}

	if err := configureKubeConfig(ctx, runner, home); err != nil {
		return err
	}

	tools, err := tooling.Prepare(ctx, false, true)
	if err != nil {
		return err
	}
	runner.Kubectl = tools.Kubectl

	if err := configureNode(ctx, runner); err != nil {
		return err
	}

	if err := installFlannel(ctx, runner); err != nil {
		return err
	}

	time.Sleep(clusterRestartDelay)

	if err := restartClusterServices(ctx, runner); err != nil {
		return err
	}

	if err := installCSIHostPath(ctx, runner); err != nil {
		return err
	}

	logx.Info("Reset and reinstall complete")
	return nil
}

func resetCluster(ctx context.Context, runner execx.Runner, home string) error {
	steps := [][]string{
		{"sudo", "iptables", "-A", "INPUT", "-p", "tcp", "--dport", "22", "-j", "ACCEPT"},
		{"sudo", toolname.Kubeadm, "reset", "-f"},
		{"sudo", "rm", "-rf", "/etc/cni/net.d", "/etc/kubernetes", "/var/lib/etcd", "/var/lib/kubelet", home},
		{"sudo", "iptables", "-P", "INPUT", "ACCEPT"},
		{"sudo", "iptables", "-P", "FORWARD", "ACCEPT"},
		{"sudo", "iptables", "-P", "OUTPUT", "ACCEPT"},
		{"sudo", "iptables", "-t", "nat", "-F"},
		{"sudo", "iptables", "-F"},
		{"sudo", "iptables", "-A", "INPUT", "-p", "tcp", "--dport", "22", "-j", "ACCEPT"},
		{"sudo", toolname.Kubeadm, "init", "--pod-network-cidr=" + flannelPodNetworkCIDR},
	}

	for _, step := range steps {
		if err := runner.Run(ctx, step[0], step[1:]...); err != nil {
			return err
		}
	}

	return nil
}

func configureKubeConfig(ctx context.Context, runner execx.Runner, home string) error {
	if err := runner.Run(ctx, "mkdir", "-p", home); err != nil {
		return err
	}

	kubeConfig := filepath.Join(home, kubeConfigFile)

	if err := runner.Run(ctx, "sudo", "cp", "-i", "/etc/kubernetes/admin.conf", kubeConfig); err != nil {
		return err
	}

	return runner.Run(
		ctx,
		"sudo", "chown",
		fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		kubeConfig,
	)
}

func configureNode(ctx context.Context, runner execx.Runner) error {
	_ = kubectl.Taint(ctx, runner, "nodes", "--all", "node-role.kubernetes.io/control-plane-")

	return kubectl.Label(
		ctx,
		runner, "nodes", "--all",
		"builtin.csi.k8s.io/hostpath=true",
		"--overwrite",
	)
}

func installFlannel(ctx context.Context, runner execx.Runner) error {
	return kubectl.Apply(
		ctx,
		runner, kubectl.OptionFilename,
		"https://github.com/flannel-io/flannel/releases/latest/download/kube-flannel.yml",
	)
}

func restartClusterServices(ctx context.Context, runner execx.Runner) error {
	if err := runner.Run(ctx, "sudo", "systemctl", "restart", "containerd"); err != nil {
		return err
	}

	if err := runner.Run(ctx, "sudo", "systemctl", "restart", "kubelet"); err != nil {
		return err
	}

	return kubectl.Wait(
		ctx,
		runner,
		"--for="+resource.ConditionReady,
		"nodes", "--all",
		"--timeout=15m",
	)
}

func installCSIHostPath(ctx context.Context, runner execx.Runner) error {
	base := csiDriverBaseURL + csiDriverVersion

	for _, path := range []string{
		csiHostPathDriverInfo,
		csiHostPathPlugin,
		csiHostPathTesting,
	} {
		if err := kubectl.Apply(ctx, runner, kubectl.OptionFilename, base+path); err != nil {
			return err
		}
	}

	for _, name := range []string{
		csiHostPathPluginStatefulSet,
		csiHostPathSocatStatefulSet,
	} {
		patch := `{"spec":{"template":{"spec":{"tolerations":[{"operator":"Exists"}]}}}}`
		if err := kubectl.Patch(ctx, runner, string(resource.TypeStatefulset), name, "-p", patch); err != nil {
			return err
		}
	}

	if err := kubectl.Apply(ctx, runner, kubectl.OptionFilename, base+csiStorageClass); err != nil {
		return err
	}

	return kubectl.Patch(
		ctx,
		runner, string(resource.TypeStorageclass), csiStorageClassName,
		"-p", `{"metadata":{"annotations":{"storageclass.kubernetes.io/is-default-class":"true"}}}`,
	)
}

func kubeConfigDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(home, ".kube"), nil
}
