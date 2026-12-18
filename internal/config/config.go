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
		BootstrapNamespace:   get("NGUILAND_BOOTSTRAP_NAMESPACE", infra.NamespacePlatform),
		LocalClusterProvider: get("NGUILAND_LOCAL_CLUSTER_PROVIDER", DockerDesktopProvider),
		PortForwardHost:      get("NGUILAND_PORT_FORWARD_HOST", "localhost"),
		PortForwardSetting:   get("NGUILAND_ENABLE_PORT_FORWARD", ""),
		PortForwardLogFile:   filepath.Clean(get("NGUILAND_PORT_FORWARD_LOG_FILE", "port-forward.log")),
		DockerDesktopNode:    get("NGUILAND_DOCKER_DESKTOP_NODE", "desktop-control-plane"),
		SopsAgeKeyFile:       get("SOPS_AGE_KEY_FILE", ""),
		WaitResourceAnimate:  getBool("WAIT_K8S_RESOURCE_ANIMATE", true),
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
