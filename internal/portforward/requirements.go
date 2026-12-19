package portforward

import (
	"fmt"
	"os/exec"
)

func checkRequirements(detached bool) error {
	commands := []string{"lsof", "kill"}
	if detached {
		commands = append(commands, "pgrep")
	}
	for _, command := range commands {
		if _, err := exec.LookPath(command); err != nil {
			return fmt.Errorf("Port forwarding requires %s on PATH: %w", command, err)
		}
	}
	return nil
}
