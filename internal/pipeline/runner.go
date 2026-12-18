package pipeline

import "github.com/nguiland/cluster-toolkit/internal/execx"

type Runner struct {
	Cmd            execx.Runner
	MonitorEnabled bool
	ManifestRoot   string
}
