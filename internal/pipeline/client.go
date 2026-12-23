package pipeline

import "github.com/nguiland/cluster-toolkit/internal/execx"

type Client struct {
	Runner         execx.Runner
	MonitorEnabled bool
	ManifestRoot   string
}
