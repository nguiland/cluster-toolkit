package kubectl

import (
	"context"
	"os/exec"

	"github.com/nguiland/cluster-toolkit/internal/execx"
	"github.com/nguiland/cluster-toolkit/internal/resource"
	"github.com/nguiland/cluster-toolkit/internal/toolname"
)

type Command string

const (
	CommandAnnotate    Command = "annotate"
	CommandApply       Command = "apply"
	CommandCreate      Command = "create"
	CommandDelete      Command = "delete"
	CommandDescribe    Command = "describe"
	CommandGet         Command = "get"
	CommandLabel       Command = "label"
	CommandPatch       Command = "patch"
	CommandPortForward Command = "port-forward"
	CommandRollout     Command = "rollout"
	CommandScale       Command = "scale"
	CommandTaint       Command = "taint"
	CommandWait        Command = "wait"
)

func AnnotateQuietStdout(ctx context.Context, runner execx.Runner, kind resource.Type, args ...string) error {
	return runQuietStdout(ctx, runner, CommandAnnotate, append([]string{string(kind)}, args...)...)
}

func Apply(ctx context.Context, runner execx.Runner, args ...string) error {
	return run(ctx, runner, CommandApply, args...)
}

func ApplyQuietStdout(ctx context.Context, runner execx.Runner, input []byte, args ...string) error {
	return PipeQuietStdout(ctx, runner, CommandApply, input, args...)
}

func Create(ctx context.Context, runner execx.Runner, args ...string) (string, error) {
	return output(ctx, runner, CommandCreate, args...)
}

func Delete(ctx context.Context, runner execx.Runner, args ...string) error {
	return run(ctx, runner, CommandDelete, args...)
}

func DeleteQuietStdout(ctx context.Context, runner execx.Runner, kind resource.Type, args ...string) error {
	return runQuietStdout(ctx, runner, CommandDelete, append([]string{string(kind)}, args...)...)
}

func Describe(ctx context.Context, runner execx.Runner, kind resource.Type, args ...string) (string, error) {
	return output(ctx, runner, CommandDescribe, append([]string{string(kind)}, args...)...)
}

func Get(ctx context.Context, runner execx.Runner, kind resource.Type, args ...string) (string, error) {
	return output(ctx, runner, CommandGet, append([]string{string(kind)}, args...)...)
}

func Label(ctx context.Context, runner execx.Runner, args ...string) error {
	return run(ctx, runner, CommandLabel, args...)
}

func Patch(ctx context.Context, runner execx.Runner, args ...string) error {
	return run(ctx, runner, CommandPatch, args...)
}

func PatchQuietStdout(ctx context.Context, runner execx.Runner, kind resource.Type, args ...string) error {
	return runQuietStdout(ctx, runner, CommandPatch, append([]string{string(kind)}, args...)...)
}

func PipeQuietStdout(ctx context.Context, runner execx.Runner, command Command, input []byte, args ...string) error {
	return runner.PipeQuietStdout(
		ctx,
		input,
		toolname.Kubectl,
		append([]string{string(command)}, args...)...,
	)
}

func PortForward(ctx context.Context, runner execx.Runner, args PortForwardArgs) *exec.Cmd {
	return runner.CommandContext(
		ctx,
		toolname.Kubectl,
		string(CommandPortForward),
		"--address="+args.Host,
		"svc/"+args.Service,
		args.Port+":"+args.Target,
		OptionNamespace,
		args.Namespace,
	)
}

func RolloutQuietStdout(ctx context.Context, runner execx.Runner, args ...string) error {
	return runQuietStdout(ctx, runner, CommandRollout, args...)
}

func Scale(ctx context.Context, runner execx.Runner, kind resource.Type, args ...string) error {
	return run(ctx, runner, CommandScale, append([]string{string(kind)}, args...)...)
}

func Taint(ctx context.Context, runner execx.Runner, args ...string) error {
	return run(ctx, runner, CommandTaint, args...)
}

func Wait(ctx context.Context, runner execx.Runner, args ...string) error {
	return run(ctx, runner, CommandWait, args...)
}

func WaitQuietStdout(ctx context.Context, runner execx.Runner, args ...string) error {
	return runQuietStdout(ctx, runner, CommandWait, args...)
}

func output(ctx context.Context, runner execx.Runner, command Command, args ...string) (string, error) {
	return runner.Output(
		ctx,
		toolname.Kubectl,
		append([]string{string(command)}, args...)...,
	)
}

func run(ctx context.Context, runner execx.Runner, command Command, args ...string) error {
	return runner.Run(
		ctx,
		toolname.Kubectl,
		append([]string{string(command)}, args...)...,
	)
}

func runQuietStdout(ctx context.Context, runner execx.Runner, command Command, args ...string) error {
	return runner.RunQuietStdout(
		ctx,
		toolname.Kubectl,
		append([]string{string(command)}, args...)...,
	)
}
