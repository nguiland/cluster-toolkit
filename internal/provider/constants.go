package provider

import "time"

const (
	KeyLocalDNS = "LOCAL_DNS_SERVER"

	JSONPathDataCorefile  = "jsonpath={.data.Corefile}"
	JSONPathDataLocalDNS  = "jsonpath={.data.LOCAL_DNS_SERVER}"
	JSONPathSpecClusterIP = "jsonpath={.spec.clusterIP}"
	JSONPathDataRootCA    = `jsonpath={.data.ca\.crt}`

	ResourceReadyTimeout = "10m"
	CoreDNSWaitTimeout   = "10m"
	RolloutTimeout       = "5m"
	NodeReadyTimeout     = "2m"
)

const PollInterval = 2 * time.Second
