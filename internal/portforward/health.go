package portforward

import (
	"net"
	"net/http"
)

func Health(addr, port string) bool {
	client := http.Client{Timeout: timeoutHealthCheck}

	resp, err := client.Get("http://" + net.JoinHostPort(addr, port))
	if err != nil {
		return false
	}

	_ = resp.Body.Close()

	return true
}
