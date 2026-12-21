package portforward

import "time"

const (
	serviceKeycloak = "keycloak-http"
	serviceForgejo  = "forgejo-http"

	portKeycloak = "9001"
	portForgejo  = "9002"

	hostDefault = "localhost"

	modeLogFile = 0600

	optionFullCommand = "-f"
)

const (
	timeoutPortCheck    = 700 * time.Millisecond
	timeoutPortBind     = 500 * time.Millisecond
	timeoutHealthCheck  = 2 * time.Second
	waitStartup         = 2 * time.Second
	intervalWatch       = 10 * time.Second
	intervalLogRotation = time.Hour
	retentionOldLog     = 2 * time.Hour
)
