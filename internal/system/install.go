package system

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"

	"github.com/nguiland/cluster-toolkit/internal/command"
	"github.com/nguiland/cluster-toolkit/internal/config"
	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/infra"
	"github.com/nguiland/cluster-toolkit/internal/logx"
)

const (
	systemdUnitDirectory = "/etc/systemd/system"
	systemdUnitTemplate  = "on-premises/systemd/port-forward.service"
)

func Install(ctx context.Context, cfg config.Config, address string) error {
	if address == "" {
		address = cfg.PortForwardHost
	}

	if _, err := exec.LookPath("systemctl"); err != nil {
		return fmt.Errorf("The systemctl command was not found; Linux with systemd is required")
	}

	root, err := findDeployRoot()
	if err != nil {
		return err
	}

	source := filepath.Join(root, systemdUnitTemplate)
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}

	userName := currentUsername()
	bootstrap := cfg.BootstrapNamespace

	service := strings.NewReplacer(
		"${"+config.EnvUser+"}", userName,
		"$"+config.EnvUser, userName,
		"${"+config.EnvOpsDeployDir+"}", root,
		"$"+config.EnvOpsDeployDir, root,
		"${"+config.EnvPortForwardHost+"}", address,
		"$"+config.EnvPortForwardHost, address,
		"${"+config.EnvBootstrapNamespace+"}", bootstrap,
		"$"+config.EnvBootstrapNamespace, bootstrap,
	).Replace(string(data))

	if exe, err := os.Executable(); err == nil {
		lines := strings.Split(service, "\n")
		for i, line := range lines {
			if strings.HasPrefix(strings.TrimSpace(line), "ExecStart=") {
				lines[i] = "ExecStart=" + exe + " " + command.PortForward + " " + command.OptionNoDetach + " " + bootstrap
			}
		}
		service = strings.Join(lines, "\n")
	}

	if err := installService(ctx, service); err != nil {
		return err
	}

	runner := execx.Runner{}
	return enableService(ctx, runner)
}

func findDeployRoot() (string, error) {
	root, err := os.Getwd()
	if err != nil {
		return "", err
	}

	for dir := root; ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, systemdUnitTemplate)); err == nil {
			root = dir
			break
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
	}

	return root, nil
}

func currentUsername() string {
	if name := os.Getenv(config.EnvUser); name != "" {
		return name
	}

	current, err := user.Current()
	if err != nil {
		return ""
	}

	return current.Username
}

func installService(ctx context.Context, service string) error {
	cmd := exec.CommandContext(
		ctx,
		"sudo", "tee",
		filepath.Join(systemdUnitDirectory, infra.ServicePortForward),
	)

	cmd.Stdin = strings.NewReader(service)
	cmd.Stdout = logx.TerminalWriter(os.Stdout)
	cmd.Stderr = logx.TerminalWriter(os.Stderr)

	return cmd.Run()
}

func enableService(ctx context.Context, runner execx.Runner) error {
	for _, args := range [][]string{
		{"daemon-reload"},
		{"enable", infra.ServicePortForward},
		{"start", infra.ServicePortForward},
	} {
		if err := runner.Run(ctx, "sudo", append([]string{"systemctl"}, args...)...); err != nil {
			return err
		}
	}

	return nil
}
