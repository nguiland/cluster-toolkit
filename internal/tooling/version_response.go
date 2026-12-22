package tooling

import "k8s.io/apimachinery/pkg/version"

type serverVersionResponse struct {
	ServerVersion version.Info `json:"serverVersion"`
}

type clientVersionResponse struct {
	ClientVersion version.Info `json:"clientVersion"`
}
