package tooling

type gitVersionInfo struct {
	GitVersion string `json:"gitVersion"`
}

type serverVersionResponse struct {
	ServerVersion gitVersionInfo `json:"serverVersion"`
}

type clientVersionResponse struct {
	ClientVersion gitVersionInfo `json:"clientVersion"`
}
