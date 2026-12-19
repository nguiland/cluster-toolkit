package portforward

import (
	"strings"

	"github.com/nguiland/cluster-toolkit/internal/config"
	"github.com/nguiland/cluster-toolkit/internal/logx"
)

func Enabled(cfg config.Config, environment string) bool {
	switch strings.ToLower(cfg.PortForwardSetting) {
	case "true":
		return true
	case "false":
		return false
	case "":
		if strings.EqualFold(environment, "local") ||
			strings.EqualFold(environment, "int") {
			logx.Warn("Port forwarding defaults to enabled for " + environment)
			return true
		}
		return false
	default:
		logx.Warn("Invalid " + config.EnvEnablePortForward + " value; expected true or false. Port forwarding is disabled")
		return false
	}
}
