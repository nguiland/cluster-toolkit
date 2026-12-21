package portforward

import (
	"context"
	"os"
	"time"

	"github.com/nguiland/cluster-toolkit/internal/config"
)

func (m Manager) Watch(ctx context.Context, cfg config.Config, namespace, host string) error {
	if err := checkRequirements(false); err != nil {
		return err
	}
	ticker := time.NewTicker(intervalWatch)
	defer ticker.Stop()

	last := time.Now()

	for {
		_ = m.Start(ctx, cfg, namespace, host)

		select {
		case <-ctx.Done():
			return ctx.Err()

		case now := <-ticker.C:
			if now.Sub(last) >= intervalLogRotation {
				rotateWatchLog(cfg.PortForwardLogFile)
				last = now
			}
		}
	}
}

func rotateWatchLog(path string) {
	if info, err := os.Stat(path); err == nil && info.Size() > 0 {
		_ = os.Rename(path, path+".old")
	}
}
