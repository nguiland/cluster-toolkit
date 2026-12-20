package portforward

import (
	"fmt"
	"os/exec"

	"github.com/nguiland/cluster-toolkit/internal/toolname"
)

func checkRequirements(detached bool) error {
	commands := []string{toolname.Lsof, toolname.Kill}
	if detached {
		commands = append(commands, toolname.Pgrep)
	}
	for _, command := range commands {
		if _, err := exec.LookPath(command); err != nil {
			return fmt.Errorf("Port forwarding requires %s on PATH: %w", command, err)
		}
	}
	return nil
}
