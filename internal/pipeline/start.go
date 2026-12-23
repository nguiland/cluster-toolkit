package pipeline

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func (c Client) Start(
	ctx context.Context,
	namespace string,
	bootstrapNamespace string,
	manifestRelativePath string,
	organization string,
) (string, error) {
	path, err := c.manifest(manifestRelativePath)
	if err != nil {
		return "", err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("Unable to read %s manifest %s: %w", resource.KindPipelineRun, path, err)
	}

	repl := strings.NewReplacer(
		"${ENVIRONMENT}", namespace,
		"${BOOTSTRAP_NAMESPACE}", bootstrapNamespace,
		"${BOOTSTRAP_ORGANIZATION}", organization,
	)

	content := repl.Replace(string(data))

	tmp, err := os.CreateTemp("", patternManifestTemp)
	if err != nil {
		return "", fmt.Errorf("Unable to create temporary %s manifest: %w", resource.KindPipelineRun, err)
	}

	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("Unable to write temporary %s manifest: %w", resource.KindPipelineRun, err)
	}

	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("Unable to close temporary %s manifest: %w", resource.KindPipelineRun, err)
	}

	out, err := kubectl.Create(
		ctx,
		c.Runner,
		kubectl.OptionFilename,
		tmpPath,
		kubectl.OptionOutput,
		"jsonpath={.metadata.name}",
	)
	if err != nil {
		return "", err
	}

	name := strings.TrimSpace(out)
	if name == "" {
		return "", fmt.Errorf("kubectl created a %s but returned an empty name", resource.KindPipelineRun)
	}

	logx.Info(fmt.Sprintf("Triggered %s %s", resource.KindPipelineRun, name))

	return name, nil
}
