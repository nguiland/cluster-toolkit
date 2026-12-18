package logx

import (
	"bytes"
	"sync/atomic"
	"testing"
)

func TestTerminalWriter_LiveSinkIsSet_RouteOutput(t *testing.T) {
	var out bytes.Buffer
	var received atomic.Int32

	SetOutputSink(func(p []byte) {
		if string(p) != "subprocess output\n" {
			t.Errorf("sink received %q", p)
		}
		received.Add(1)
	})
	defer SetOutputSink(nil)

	w := TerminalWriter(&out)
	if _, err := w.Write([]byte("subprocess output\n")); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 {
		t.Fatalf("write bypassed live sink: %q", out.String())
	}
	if received.Load() != 1 {
		t.Fatalf("sink calls = %d, want 1", received.Load())
	}
}

func TestTerminalWriter_MultipleWritesOccurConcurrently_SerializeOutput(t *testing.T) {
	var out bytes.Buffer
	w := TerminalWriter(&out)
	const n = 100
	done := make(chan struct{}, n)

	for range n {
		go func() {
			_, _ = w.Write([]byte("line\n"))
			done <- struct{}{}
		}()
	}

	for range n {
		<-done
	}

	if got := bytes.Count(out.Bytes(), []byte("line\n")); got != n {
		t.Fatalf("got %d complete lines, want %d", got, n)
	}
}
