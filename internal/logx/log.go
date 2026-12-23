package logx

import (
	"fmt"
	"io"
	"os"
	"sync"
	"time"
)

// outputMu serializes application logs and subprocess output. While a live
// terminal UI is active, writes are handed to its event loop instead of
// writing behind the renderer.
var outputMu sync.Mutex
var outputSink func([]byte)

// SetOutputSink routes terminal output to a live terminal UI. The sink must
// enqueue data and return promptly; it must not write to the terminal.
func SetOutputSink(sink func([]byte)) {
	outputMu.Lock()
	outputSink = sink
	outputMu.Unlock()
}

type terminalWriter struct{ out io.Writer }

var _ io.Writer = terminalWriter{}

func (w terminalWriter) Write(p []byte) (int, error) {
	outputMu.Lock()
	defer outputMu.Unlock()
	if outputSink != nil {
		outputSink(append([]byte(nil), p...))
		return len(p), nil
	}
	return w.out.Write(p)
}

// TerminalWriter serializes subprocess output with application log messages
// and routes it through the active TUI when one is running.
func TerminalWriter(out io.Writer) io.Writer {
	return terminalWriter{out: out}
}

func write(out *os.File, level, color, msg string) {
	line := fmt.Appendf(
		nil,
		"%s %s%-5s\033[0m %s\n",
		time.Now().Format("2006-01-02T15:04:05"),
		color,
		level,
		msg,
	)
	outputMu.Lock()
	defer outputMu.Unlock()
	if outputSink != nil {
		outputSink(line)
		return
	}
	_, _ = out.Write(line)
}

func Info(s string)  { write(os.Stdout, "INFO", "\033[32m", s) }
func Warn(s string)  { write(os.Stderr, "WARN", "\033[33m", s) }
func Error(s string) { write(os.Stderr, "ERROR", "\033[31m", s) }
func Debug(s string) { write(os.Stderr, "DEBUG", "\033[36m", s) }
