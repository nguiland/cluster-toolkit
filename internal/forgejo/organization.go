package forgejo

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
	corev1 "k8s.io/api/core/v1"
)

func (c Client) EnsureOrganization(
	ctx context.Context,
	namespace string,
	credentialsNamespace string,
	url string,
	organization string,
) error {
	username, password, err := c.adminCredentials(ctx, credentialsNamespace)
	if err != nil {
		return err
	}

	if err := c.waitForCertificates(ctx, namespace); err != nil {
		return err
	}

	client, err := c.organizationHTTPClient(ctx)
	if err != nil {
		return err
	}

	return ensurePrivateOrganization(ctx, client, url, organization, username, password)
}

func (c Client) adminCredentials(ctx context.Context, namespace string) (string, string, error) {
	raw, err := kubectl.Get(
		ctx,
		c.Runner,
		resource.KindSecret,
		infra.SecretForgejoAdmin,
		kubectl.OptionNamespace,
		namespace,
		kubectl.OptionOutput,
		kubectl.OutputJSON,
	)
	if err != nil {
		return "", "", err
	}

	var secret corev1.Secret

	if err := json.Unmarshal([]byte(raw), &secret); err != nil {
		return "", "", fmt.Errorf("Unable to parse Forgejo administrator credentials: %w", err)
	}

	username := string(secret.Data[keyForgejoAdminUsername])
	password := string(secret.Data[keyForgejoAdminPassword])

	if username == "" || password == "" {
		return "", "", fmt.Errorf("Forgejo administrator credentials are missing")
	}

	return username, password, nil
}

func ensurePrivateOrganization(
	ctx context.Context,
	client *http.Client,
	url string,
	organization string,
	username string,
	password string,
) error {
	for attempt := range countForgejoRetry {
		statusCode, visibility, err := lookupOrganization(
			ctx,
			client,
			url,
			organization,
			username,
			password,
		)
		if err != nil {
			if attempt < countForgejoRetry-1 {
				time.Sleep(intervalForgejoRetry)
				continue
			}

			return err
		}

		switch statusCode {
		case http.StatusBadGateway,
			http.StatusServiceUnavailable,
			http.StatusGatewayTimeout:
			time.Sleep(intervalForgejoRetry)
			continue

		case http.StatusOK:
			if visibility != visibilityPrivate {
				return fmt.Errorf(
					"Forgejo organization %s has visibility %s; expected private",
					organization,
					visibility,
				)
			}

			logx.Info("Forgejo organization " + organization + " already exists and is private")
			return nil

		case http.StatusNotFound:
			created, err := createOrganization(
				ctx,
				client,
				url,
				organization,
				username,
				password,
			)
			if err != nil {
				return err
			}

			if created {
				return nil
			}

			continue

		default:
			return fmt.Errorf("Forgejo organization lookup returned HTTP %d", statusCode)
		}
	}

	return fmt.Errorf("Could not create or verify Forgejo organization %s", organization)
}

func lookupOrganization(
	ctx context.Context,
	client *http.Client,
	url string,
	organization string,
	username string,
	password string,
) (int, string, error) {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		strings.TrimRight(url, "/")+pathForgejoOrganizationsAPI+"/"+organization,
		nil,
	)
	if err != nil {
		return 0, "", err
	}

	req.SetBasicAuth(username, password)

	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, "", nil
	}

	var org struct {
		Visibility string `json:"visibility"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&org); err != nil {
		return 0, "", err
	}

	return resp.StatusCode, org.Visibility, nil
}

func createOrganization(
	ctx context.Context,
	client *http.Client,
	url string,
	organization string,
	username string,
	password string,
) (bool, error) {
	body := strings.NewReader(
		`{"username":"` + organization + `","visibility":"private"}`,
	)

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		strings.TrimRight(url, "/")+pathForgejoOrganizationsAPI,
		body,
	)
	if err != nil {
		return false, err
	}

	req.SetBasicAuth(username, password)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusCreated, http.StatusOK:
		return true, nil
	case http.StatusConflict:
		return false, nil
	default:
		return false, fmt.Errorf(
			"Forgejo organization creation returned HTTP %d",
			resp.StatusCode,
		)
	}
}
