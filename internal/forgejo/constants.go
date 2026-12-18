package forgejo

import "time"

const (
	forgejoSchemeKey = "FORGEJO_SCHEME"
	forgejoHostKey   = "FORGEJO_HOST"

	imageRegistryHostKey = "IMAGE_REGISTRY_HOST"
	imageRegistryPortKey = "IMAGE_REGISTRY_PORT"

	forgejoAdminUsernameKey = "username"
	forgejoAdminPasswordKey = "password"

	rootCACertificateKey = "ca.crt"

	dockerConfigJSONKey    = ".dockerconfigjson"
	dockerConfigSecretType = "kubernetes.io/dockerconfigjson"

	forgejoOrganizationsAPIPath = "/api/v1/orgs"
	privateVisibility           = "private"
)

const (
	certificateWaitTimeout = "10m"

	forgejoHTTPTimeout   = 20 * time.Second
	forgejoRetryInterval = 2 * time.Second
	forgejoRetryCount    = 10
)
