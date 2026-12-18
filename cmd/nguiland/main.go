package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/nguiland/cluster-toolkit/internal/cli"
	"github.com/nguiland/cluster-toolkit/internal/config"
	"github.com/nguiland/cluster-toolkit/internal/logx"
)

func main() {
	if err := execute(); err != nil {
		logx.Error(err.Error())
		os.Exit(1)
	}
}

func execute() error {
	ctx, cancel := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer cancel()

	cfg := config.Load()

	return cli.Run(ctx, cfg, os.Args[1:])
}
