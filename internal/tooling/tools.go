package tooling

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"

	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/toolname"
	"k8s.io/apimachinery/pkg/util/version"
)

const (
	versionMinKubectl     = "v1.36.1"
	versionMinKubernetes  = "v1.37.0"
	versionDefaultKubectl = "v1.37.0"
	versionMinFlux        = "v2.10.2"
)

type Tools struct {
	Kubectl string
	Flux    string
}

// Prepare resolves the tools needed by a command and checks the target cluster when requested.
func Prepare(ctx context.Context, needFlux, checkCluster bool) (Tools, error) {
	r := resolver{goos: runtime.GOOS, goarch: runtime.GOARCH}

	kubectl, err := resolveKubectl(ctx, r, checkCluster)
	if err != nil {
		return Tools{}, err
	}

	var flux string
	if needFlux {
		flux, _, err = r.resolve(ctx, toolRequirement{
			tool:            toolname.Flux,
			minimumVersion:  versionMinFlux,
			downloadVersion: versionMinFlux,
		})
		if err != nil {
			return Tools{}, err
		}
	}
	return Tools{Kubectl: kubectl, Flux: flux}, nil
}

func resolveKubectl(ctx context.Context, r resolver, checkCluster bool) (string, error) {
	requirement := toolRequirement{
		tool:            toolname.Kubectl,
		minimumVersion:  versionMinKubectl,
		downloadVersion: versionDefaultKubectl,
	}
	kubectl, clientVersion, err := r.resolve(ctx, requirement)
	if err != nil {
		return "", err
	}
	if !checkCluster {
		return kubectl, nil
	}
	serverVersion, err := kubernetesVersion(ctx, kubectl)
	if err != nil {
		return "", err
	}
	if compatibleKubectl(clientVersion, serverVersion) {
		return kubectl, nil
	}

	logx.Warn(fmt.Sprintf("kubectl %s is outside the supported version skew for Kubernetes %s; using a matching client", clientVersion, serverVersion))
	requirement.downloadVersion = fmt.Sprintf("v%d.%d.%d", serverVersion.Major(), serverVersion.Minor(), serverVersion.Patch())
	kubectl, clientVersion, err = r.cachedOrDownload(ctx, requirement)
	if err != nil {
		return "", err
	}
	if !compatibleKubectl(clientVersion, serverVersion) {
		return "", fmt.Errorf("kubectl %s is incompatible with Kubernetes %s", clientVersion, serverVersion)
	}
	return kubectl, nil
}

// kubernetesVersion checks the server version against the supported minimum.
func kubernetesVersion(ctx context.Context, kubectl string) (*version.Version, error) {
	out, err := exec.CommandContext(ctx, kubectl, "version", "-o", "json").Output()
	if err != nil {
		return nil, commandError("Could not query the Kubernetes server version", err)
	}
	var response serverVersionResponse
	if err := json.Unmarshal(out, &response); err != nil {
		return nil, fmt.Errorf("Could not decode Kubernetes server version response: %w", err)
	}
	v, err := version.ParseSemantic(response.ServerVersion.GitVersion)
	if err != nil {
		return nil, fmt.Errorf("Could not parse Kubernetes server version %q: %w", response.ServerVersion.GitVersion, err)
	}
	if !v.AtLeast(version.MustParseSemantic(versionMinKubernetes)) {
		return nil, fmt.Errorf("Kubernetes %s is unsupported; version %s or newer is required", v, versionMinKubernetes)
	}
	return v, nil
}

// CheckKubeadmVersion prevents resetting a host with an unsupported kubeadm.
func CheckKubeadmVersion(ctx context.Context) error {
	out, err := exec.CommandContext(ctx, toolname.Kubeadm, "version", "-o", "short").Output()
	if err != nil {
		return commandError("Could not determine the kubeadm version", err)
	}
	v, err := version.ParseSemantic(strings.TrimSpace(string(out)))
	if err != nil {
		return fmt.Errorf("Could not parse kubeadm version output %q: %w", out, err)
	}
	if !v.AtLeast(version.MustParseSemantic(versionMinKubernetes)) {
		return fmt.Errorf("kubeadm %s is unsupported; version %s or newer is required", v, versionMinKubernetes)
	}
	return nil
}

func compatibleKubectl(client, server *version.Version) bool {
	clientMajor, serverMajor := client.Major(), server.Major()
	if clientMajor != serverMajor {
		return false
	}
	clientMinor, serverMinor := client.Minor(), server.Minor()
	return clientMinor <= serverMinor+1 && serverMinor <= clientMinor+1
}

func commandError(action string, err error) error {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && len(exitErr.Stderr) > 0 {
		return fmt.Errorf("%s: %w: %s", action, err, strings.TrimSpace(string(exitErr.Stderr)))
	}
	return fmt.Errorf("%s: %w", action, err)
}
