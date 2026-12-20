package system

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/nguiland/cluster-toolkit/internal/config"
	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
)

const (
	ageKeyPrefix     = "AGE-SECRET-KEY-"
	ageKeyTempPrefix = "age-key-"
	ageKeySecretName = "sops-age-keys"
)

var errInstallationCancelled = fmt.Errorf("Installation cancelled")

func readAgeKey(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("%s must point to an existing age private key file", config.EnvSopsAgeKey)
	}

	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, ageKeyPrefix) {
			return line, nil
		}
	}

	if err := scanner.Err(); err != nil {
		return "", err
	}

	return "", fmt.Errorf("No age private key found in %s", path)
}

func confirmAgeKey(path string) bool {
	fmt.Fprintf(
		logx.TerminalWriter(os.Stdout),
		"The %s variable points to %q. Use this key for deployment? [y/n] ",
		config.EnvSopsAgeKey,
		path,
	)

	var answer string
	fmt.Scanln(&answer)

	return answer == "y" || answer == "Y"
}

func installAgeKey(ctx context.Context, runner execx.Runner, key string) error {
	file, err := os.CreateTemp("", ageKeyTempPrefix+"*")
	if err != nil {
		return err
	}

	tmpPath := file.Name()
	defer os.Remove(tmpPath)

	_ = file.Chmod(0600)
	_, _ = file.WriteString(key + "\n")
	file.Close()

	data, err := kubectl.Create(
		ctx,
		runner, string(resource.TypeSecret), "generic", ageKeySecretName,
		kubectl.OptionNamespace, infra.NamespaceFluxSystem,
		kubectl.OptionFromFile+"=identity.agekey="+tmpPath,
		kubectl.OptionDryRun+"=client",
		kubectl.OptionOutput, kubectl.OutputYAML,
	)

	if err != nil {
		return err
	}

	return kubectl.ApplyQuietStdout(ctx, runner, []byte(data), kubectl.OptionFilename, "-")
}
