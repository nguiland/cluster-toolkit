package deploy

import (
	"context"
	"testing"

	"github.com/nguiland/cluster-toolkit/internal/config"
)

func TestConfigureProvider_LocalProviderIsUnsupported_ReturnError(t *testing.T) {
	tests := []string{"kind", "docker_desktop"}

	for _, provider := range tests {
		t.Run(provider, func(t *testing.T) {
			app := App{
				cfg: config.Config{
					LocalClusterProvider: provider,
				},
			}

			if err := app.configureProvider(context.Background(), "local"); err == nil {
				t.Fatal("configureProvider() returned nil, want error")
			}
		})
	}
}

func TestConfigureProvider_EnvironmentIsNonLocal_DoNotReturnError(t *testing.T) {
	app := App{
		cfg: config.Config{
			LocalClusterProvider: "kind",
		},
	}

	if err := app.configureProvider(context.Background(), "prod"); err != nil {
		t.Fatalf("configureProvider() returned error %v, want nil", err)
	}
}

func TestConfigureRegistryAuth_LocalProviderIsUnsupported_ReturnError(t *testing.T) {
	tests := []string{"kind", "docker_desktop"}

	for _, provider := range tests {
		t.Run(provider, func(t *testing.T) {
			app := App{
				cfg: config.Config{
					LocalClusterProvider: provider,
				},
			}

			if err := app.configureRegistryAuth(context.Background(), "local"); err == nil {
				t.Fatal("configureRegistryAuth() returned nil, want error")
			}
		})
	}
}

func TestConfigureRegistryAuth_EnvironmentIsNonLocal_DoNotReturnError(t *testing.T) {
	app := App{
		cfg: config.Config{
			LocalClusterProvider: "kind",
		},
	}

	if err := app.configureRegistryAuth(context.Background(), "prod"); err != nil {
		t.Fatalf("configureRegistryAuth() returned error %v, want nil", err)
	}
}
