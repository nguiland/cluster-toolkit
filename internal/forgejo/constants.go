package forgejo

import "time"

const (
	keyForgejoScheme = "FORGEJO_SCHEME"
	keyForgejoHost   = "FORGEJO_HOST"

	keyImageRegistryHost = "IMAGE_REGISTRY_HOST"
	keyImageRegistryPort = "IMAGE_REGISTRY_PORT"

	keyForgejoAdminUsername = "username"
	keyForgejoAdminPassword = "password"

	keyRootCACertificate = "ca.crt"

	keyDockerConfigJSON    = ".dockerconfigjson"
	typeDockerConfigSecret = "kubernetes.io/dockerconfigjson"

	pathForgejoOrganizationsAPI = "/api/v1/orgs"
	visibilityPrivate           = "private"
)

const (
	timeoutCertificateWait = "10m"

	timeoutForgejoHTTP   = 20 * time.Second
	intervalForgejoRetry = 2 * time.Second
	countForgejoRetry    = 10
)
