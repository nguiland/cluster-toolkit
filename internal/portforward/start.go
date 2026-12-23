package portforward

import (
	"context"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"github.com/nguiland/cluster-toolkit/internal/config"
	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/kubectl"
	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
	"github.com/nguiland/cluster-toolkit/internal/toolname"
)

func (m Manager) Start(ctx context.Context, cfg config.Config, namespace, host string) error {
	if host == "" {
		host = cfg.PortForwardHost
	}

	services := []struct {
		port string
		name string
	}{
		{portKeycloak, serviceKeycloak},
		{portForgejo, serviceForgejo},
	}

	for _, service := range services {
		args := kubectl.PortForwardArgs{
			Host:      host,
			Port:      service.port,
			Service:   service.name,
			Namespace: namespace,
		}

		if err := m.startOne(ctx, cfg, args); err != nil {
			logx.Warn(err.Error())
		}
	}

	return nil
}

func (m Manager) startOne(
	ctx context.Context,
	cfg config.Config,
	args kubectl.PortForwardArgs,
) error {
	if m.checkExistingForward(ctx, args.Host, args.Port) {
		return nil
	}

	target, err := m.serviceTargetPort(ctx, args.Service, args.Namespace)
	if err != nil {
		return err
	}

	args.Target = target

	return startForward(m.Runner, args, cfg.PortForwardLogFile)
}

func (m Manager) checkExistingForward(
	ctx context.Context,
	host, port string,
) bool {
	conn, err := net.DialTimeout(
		"tcp",
		net.JoinHostPort(host, port),
		timeoutPortCheck,
	)
	if err != nil {
		return false
	}
	_ = conn.Close()

	if Health(host, port) {
		logx.Info("Port " + port + " on " + host + " is active and healthy")
		return true
	}

	logx.Warn(
		"Port " + port +
			" is listening but the forwarded service is unresponsive; restarting the tunnel",
	)

	pids, err := m.Runner.Output(
		ctx,
		toolname.Lsof,
		"-tni",
		"@"+host+":"+port,
		"-sTCP:LISTEN",
	)
	if err == nil {
		for pid := range strings.FieldsSeq(pids) {
			_ = m.Runner.Run(ctx, toolname.Kill, "-9", pid)
		}
	}

	return false
}

func (m Manager) serviceTargetPort(
	ctx context.Context,
	svc, namespace string,
) (string, error) {
	if _, err := kubectl.Get(
		ctx,
		m.Runner,
		resource.KindService,
		svc,
		kubectl.OptionNamespace,
		namespace,
	); err != nil {
		return "", fmt.Errorf("%s %s/%s was not found", resource.KindService, namespace, svc)
	}

	target, err := kubectl.Get(
		ctx,
		m.Runner,
		resource.KindService,
		svc,
		kubectl.OptionNamespace,
		namespace,
		kubectl.OptionOutput,
		"jsonpath={.spec.ports[0].port}",
	)
	if err != nil {
		return "", err
	}

	return target, nil
}

func startForward(runner execx.Runner, args kubectl.PortForwardArgs, logPath string) error {
	cmd := kubectl.PortForward(context.Background(), runner, args)

	f, err := os.OpenFile(
		logPath,
		os.O_CREATE|os.O_APPEND|os.O_WRONLY,
		modeLogFile,
	)
	if err != nil {
		return err
	}

	cmd.Stdout = f
	cmd.Stderr = f

	if err := cmd.Start(); err != nil {
		_ = f.Close()
		return err
	}

	go func() {
		_ = cmd.Wait()
		_ = f.Close()
	}()

	time.Sleep(waitStartup)

	conn, err := net.DialTimeout(
		"tcp",
		net.JoinHostPort(args.Host, args.Port),
		timeoutPortBind,
	)
	if err == nil {
		_ = conn.Close()
		logx.Info(
			"Forwarded " + args.Host + ":" + args.Port +
				" -> svc/" + args.Service + ":" + args.Target,
		)
		return nil
	}

	return fmt.Errorf(
		"port-forward process did not bind %s:%s; inspect %s for details",
		args.Host,
		args.Port,
		logPath,
	)
}
