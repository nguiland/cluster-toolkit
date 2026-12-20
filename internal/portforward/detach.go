package portforward

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/nguiland/cluster-toolkit/internal/command"
	"github.com/nguiland/cluster-toolkit/internal/config"
	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/toolname"
)

func (m Manager) Detach(
	ctx context.Context,
	cfg config.Config,
	namespace, host string,
) error {
	if err := checkRequirements(true); err != nil {
		return err
	}
	if host == "" {
		host = defaultHost
	}

	logPath := cfg.PortForwardLogFile

	rotateDetachLog(logPath)

	f, err := os.OpenFile(
		logPath,
		os.O_CREATE|os.O_APPEND|os.O_WRONLY,
		logFileMode,
	)
	if err != nil {
		return err
	}

	exe, err := os.Executable()
	if err != nil {
		_ = f.Close()
		return err
	}

	m.stopExistingWatchdogs(ctx, exe, namespace)

	if err := startWatchdog(exe, namespace, host, f); err != nil {
		_ = f.Close()
		return err
	}

	_ = f.Close()

	logx.Info("Port-forward watchdog started in background; logs: " + logPath)

	return nil
}

func rotateDetachLog(path string) {
	oldPath := path + ".old"

	if old, err := os.Stat(oldPath); err == nil &&
		time.Since(old.ModTime()) > oldLogRetention {
		_ = os.Remove(oldPath)
	}

	if info, err := os.Stat(path); err == nil && info.Size() > 0 {
		_ = os.Remove(oldPath)
		_ = os.Rename(path, oldPath)
	}
}

func (m Manager) stopExistingWatchdogs(
	ctx context.Context,
	exe, namespace string,
) {
	pids, err := m.Runner.Output(
		ctx,
		toolname.Pgrep,
		optionFullCommand,
		exe+" "+command.PortForward+" "+command.OptionNoDetach+" "+namespace,
	)
	if err != nil {
		return
	}

	for pid := range strings.FieldsSeq(pids) {
		if pid != fmt.Sprint(os.Getpid()) {
			_ = m.Runner.Run(ctx, toolname.Kill, "-9", pid)
		}
	}
}

func startWatchdog(
	exe, namespace, host string,
	f *os.File,
) error {
	cmd := exec.Command(exe, command.PortForward, command.OptionNoDetach, namespace)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Env = append(
		os.Environ(),
		config.EnvPortForwardHost+"="+host,
	)
	cmd.Stdout = f
	cmd.Stderr = f

	if err := cmd.Start(); err != nil {
		return err
	}

	go func() {
		_ = cmd.Wait()
		_ = f.Close()
	}()

	return nil
}
