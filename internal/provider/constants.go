package provider

import "time"

const (
	KeyLocalDNS = "LOCAL_DNS_SERVER"

	JSONPathDataCorefile  = "jsonpath={.data.Corefile}"
	JSONPathDataLocalDNS  = "jsonpath={.data.LOCAL_DNS_SERVER}"
	JSONPathSpecClusterIP = "jsonpath={.spec.clusterIP}"
	JSONPathDataRootCA    = `jsonpath={.data.ca\.crt}`

	TimeoutResourceReady = "10m"
	TimeoutCoreDNSWait   = "10m"
	TimeoutRollout       = "5m"
	TimeoutNodeReady     = "2m"
)

const IntervalPoll = 2 * time.Second
