package execx

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/nguiland/cluster-toolkit/internal/logx"
)

type Runner struct{}

func (Runner) Run(ctx context.Context, name string, args ...string) error {
	c := exec.CommandContext(ctx, name, args...)
	c.Stdin = os.Stdin
	c.Stdout = logx.TerminalWriter(os.Stdout)
	c.Stderr = logx.TerminalWriter(os.Stderr)
	if err := c.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return nil
}

// RunQuietStdout runs a command without forwarding its stdout to the CLI.
// Stderr remains visible, matching shell commands redirected with >/dev/null.
func (Runner) RunQuietStdout(ctx context.Context, name string, args ...string) error {
	c := exec.CommandContext(ctx, name, args...)
	c.Stdin = os.Stdin
	c.Stdout = io.Discard
	c.Stderr = logx.TerminalWriter(os.Stderr)
	if err := c.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return nil
}

func (Runner) Output(ctx context.Context, name string, args ...string) (string, error) {
	c := exec.CommandContext(ctx, name, args...)
	var out, stderr bytes.Buffer
	c.Stdout = &out
	c.Stderr = &stderr
	if err := c.Run(); err != nil {
		return "", fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

func (r Runner) Pipe(ctx context.Context, input []byte, name string, args ...string) error {
	c := exec.CommandContext(ctx, name, args...)
	c.Stdin = bytes.NewReader(input)
	c.Stdout = logx.TerminalWriter(os.Stdout)
	c.Stderr = logx.TerminalWriter(os.Stderr)
	if err := c.Run(); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// PipeQuietStdout sends input to a command while suppressing its stdout.
// Stderr remains visible so failures retain their diagnostics.
func (r Runner) PipeQuietStdout(ctx context.Context, input []byte, name string, args ...string) error {
	c := exec.CommandContext(ctx, name, args...)
	c.Stdin = bytes.NewReader(input)
	c.Stdout = io.Discard
	c.Stderr = logx.TerminalWriter(os.Stderr)
	if err := c.Run(); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}
