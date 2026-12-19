package config

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/nguiland/cluster-toolkit/internal/infra"
)

const DockerDesktopProvider = "docker-desktop"

type Config struct {
	BootstrapNamespace   string
	LocalClusterProvider string
	PortForwardHost      string
	PortForwardSetting   string
	PortForwardLogFile   string
	DockerDesktopNode    string
	SopsAgeKeyFile       string
	WaitResourceAnimate  bool
}

func Load() Config {
	return Config{
		BootstrapNamespace:   get(EnvBootstrapNamespace, infra.NamespacePlatform),
		LocalClusterProvider: get(EnvLocalClusterProvider, DockerDesktopProvider),
		PortForwardHost:      get(EnvPortForwardHost, "localhost"),
		PortForwardSetting:   get(EnvEnablePortForward, ""),
		PortForwardLogFile:   filepath.Clean(get(EnvPortForwardLogFile, "port-forward.log")),
		DockerDesktopNode:    get(EnvDockerDesktopNode, "desktop-control-plane"),
		SopsAgeKeyFile:       get(EnvSopsAgeKey, ""),
		WaitResourceAnimate:  getBool(EnvWaitK8sResourceAnimate, true),
	}
}

func get(key, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value != "" {
		return value
	}

	return fallback
}

func getBool(key string, fallback bool) bool {
	value := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	if value == "" {
		return fallback
	}

	return value != "false"
}
