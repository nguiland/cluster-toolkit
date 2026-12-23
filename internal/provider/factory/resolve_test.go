package factory

import (
	"testing"

	"github.com/nguiland/cluster-toolkit/internal/config"
	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/provider/dockerdesktop"
)

func TestResolve_DockerDesktopProviderIsSelected_ReturnDockerDesktop(t *testing.T) {
	runner := execx.Runner{}

	for _, providerName := range []string{config.ProviderDockerDesktop, "Docker-Desktop"} {
		cfg := config.Config{
			LocalClusterProvider: providerName,
			DockerDesktopNode:    "custom-node",
		}

		resolved, ok, err := Resolve(cfg, "local", runner)
		if err != nil {
			t.Fatalf("Resolve(%q, local) returned unexpected error: %v", providerName, err)
		}
		if !ok {
			t.Fatalf("Resolve(%q, local) = false, want true", providerName)
		}

		dd, isDockerDesktop := resolved.(dockerdesktop.DockerDesktop)
		if !isDockerDesktop {
			t.Fatalf("Resolve(%q, local) returned %T, want DockerDesktop", providerName, resolved)
		}
		if dd.Node != "custom-node" {
			t.Errorf("DockerDesktop.Node = %q, want custom-node", dd.Node)
		}
	}
}

func TestResolve_UnsupportedProviderIsConfigured_ReturnError(t *testing.T) {
	runner := execx.Runner{}

	for _, unsupported := range []string{"", "docker_desktop", "kind"} {
		resolved, ok, err := Resolve(
			config.Config{LocalClusterProvider: unsupported},
			"local",
			runner,
		)
		if err == nil || ok || resolved != nil {
			t.Fatalf(
				"Resolve(%q, local) = (%v, ok=%v, err=%v), want (nil, false, error)",
				unsupported,
				resolved,
				ok,
				err,
			)
		}
	}
}

func TestResolve_NonLocalEnvironmentIsUsed_ReturnNoProvider(t *testing.T) {
	runner := execx.Runner{}

	resolved, ok, err := Resolve(
		config.Config{LocalClusterProvider: "kind"},
		"prod",
		runner,
	)
	if err != nil || ok || resolved != nil {
		t.Fatalf(
			"Resolve(kind, prod) = (%v, ok=%v, err=%v), want (nil, false, nil)",
			resolved,
			ok,
			err,
		)
	}
}
