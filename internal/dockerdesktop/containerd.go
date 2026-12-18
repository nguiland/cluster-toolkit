package dockerdesktop

import (
	"context"
	"encoding/base64"
	"fmt"

	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/provider"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func (d DockerDesktop) installRegistryTrust(ctx context.Context) error {
	cert, err := kubectl.Get(
		ctx,
		d.Runner,
		string(resource.TypeSecret),
		infra.SecretRootCAPublic,
		kubectl.OptionNamespace,
		infra.NamespaceCertManager,
		kubectl.OptionOutput,
		provider.JSONPathDataRootCA,
	)
	if err != nil {
		return err
	}

	decoded, err := base64.StdEncoding.DecodeString(cert)
	if err != nil {
		return fmt.Errorf("Invalid root CA certificate data: %w", err)
	}

	if err := d.Runner.Pipe(
		ctx,
		decoded,
		"docker",
		"exec",
		"-i",
		d.Node,
		"sh",
		"-ec",
		"mkdir -p /etc/containerd/certs.d/host.docker.internal:443 && cat > "+containerdCertPath,
	); err != nil {
		return err
	}

	return d.Runner.Pipe(
		ctx,
		[]byte(containerdHostsConfig),
		"docker",
		"exec",
		"-i",
		d.Node,
		"sh",
		"-ec",
		"cat > "+containerdConfigPath,
	)
}
