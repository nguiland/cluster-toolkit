package dockerdesktop

import (
	"context"
	"fmt"

	"github.com/nguiland/cluster-toolkit/internal/logx"
)

func (d DockerDesktop) ConfigureRegistryAuth(ctx context.Context) error {
	logx.Info("Preparing Docker Desktop node DNS and CA trust for Forgejo image pulls")

	if err := d.require(ctx); err != nil {
		return err
	}

	if err := d.waitForRegistryPrerequisites(ctx); err != nil {
		return err
	}

	core, err := d.coreDNSCorefile(ctx)
	if err != nil {
		return err
	}

	if !containsCoreDNSRewrite(core) {
		return fmt.Errorf("CoreDNS is missing local Forgejo token-realm rewrite")
	}

	upstream, err := d.nodeDNSUpstream(ctx)
	if err != nil {
		return err
	}

	clusterDNS, err := d.clusterDNS(ctx, upstream)
	if err != nil {
		return err
	}

	if err := d.ensureCoreDNSForward(ctx, core, upstream); err != nil {
		return err
	}

	logx.Info("Configuring the Docker Desktop node to use cluster DNS")
	if err := d.configureNodeDNS(ctx, clusterDNS); err != nil {
		return err
	}

	if err := d.installRegistryTrust(ctx); err != nil {
		return err
	}

	logx.Info("Configured Docker Desktop node DNS, CA trust and Forgejo registry route")
	return nil
}
