package portforward

import "time"

const (
	keycloakService = "keycloak-http"
	forgejoService  = "forgejo-http"

	keycloakPort = "9001"
	forgejoPort  = "9002"

	defaultHost = "localhost"

	hostEnvVar = "NGUILAND_PORT_FORWARD_HOST"

	logFileMode = 0600
)

const (
	portCheckTimeout    = 700 * time.Millisecond
	portBindTimeout     = 500 * time.Millisecond
	healthCheckTimeout  = 2 * time.Second
	startupWait         = 2 * time.Second
	watchInterval       = 10 * time.Second
	logRotationInterval = time.Hour
	oldLogRetention     = 2 * time.Hour
)
