package forgejo

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
	"github.com/nguiland/cluster-toolkit/internal/waiter"
)

func (c Client) waitForCertificates(ctx context.Context, namespace string) error {
	for _, name := range []string{infra.KustomizationRootCA, infra.KustomizationRootCAPublic} {
		if _, err := kubectl.Get(
			ctx,
			c.Runner,
			string(resource.TypeKustomization),
			name,
			kubectl.OptionNamespace,
			namespace,
		); err != nil {
			continue
		}

		ref := resource.NewReference(namespace, name, resource.TypeKustomization)

		if err := (waiter.ResourceWaiter{Runner: c.Runner}).Wait(
			ctx,
			ref,
			resource.ConditionReady,
			certificateWaitTimeout,
		); err != nil {
			return err
		}
	}

	return nil
}

func (c Client) organizationHTTPClient(ctx context.Context) (*http.Client, error) {
	roots, _ := x509.SystemCertPool()
	if roots == nil {
		roots = x509.NewCertPool()
	}

	if err := c.appendRootCA(ctx, roots); err != nil {
		return nil, err
	}

	return &http.Client{
		Timeout: forgejoHTTPTimeout,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				RootCAs:    roots,
				MinVersion: tls.VersionTLS12,
			},
		},
	}, nil
}

func (c Client) appendRootCA(ctx context.Context, roots *x509.CertPool) error {
	if _, err := kubectl.Get(
		ctx,
		c.Runner,
		string(resource.TypeSecret),
		infra.SecretRootCAPublic,
		kubectl.OptionNamespace,
		infra.NamespaceCertManager,
	); err != nil {
		return nil
	}

	raw, err := kubectl.Get(
		ctx,
		c.Runner,
		string(resource.TypeSecret),
		infra.SecretRootCAPublic,
		kubectl.OptionNamespace,
		infra.NamespaceCertManager,
		kubectl.OptionOutput,
		kubectl.OutputJSON,
	)
	if err != nil {
		return err
	}

	var secret struct {
		Data map[string]string `json:"data"`
	}

	if err := json.Unmarshal([]byte(raw), &secret); err != nil {
		return err
	}

	pem, err := base64.StdEncoding.DecodeString(
		secret.Data[rootCACertificateKey],
	)
	if err != nil || !roots.AppendCertsFromPEM(pem) {
		return fmt.Errorf(
			"%s %s/%s contains an invalid %s certificate",
			resource.KindSecret,
			infra.NamespaceCertManager,
			infra.SecretRootCAPublic,
			rootCACertificateKey,
		)
	}

	logx.Info(fmt.Sprintf("Using %s/%s for Forgejo API TLS", infra.NamespaceCertManager, infra.SecretRootCAPublic))

	return nil
}
