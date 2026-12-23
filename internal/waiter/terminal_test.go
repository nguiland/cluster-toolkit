package waiter

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestTaskModel_TerminalIsResized_KeepFrameWithinBounds(t *testing.T) {
	model := newTaskModel(make(chan struct{}))
	model.width, model.height = 54, 18

	for i := range 12 {
		name := fmt.Sprintf("task-%02d", i)
		updated, _ := model.Update(taskChangedMsg{
			task: Task{
				Name:    name,
				Detail:  "waiting",
				State:   "running",
				Started: time.Now(),
			},
		})
		model = updated.(taskModel)
	}

	for i := range 40 {
		updated, _ := model.Update(outputMsg{
			data: fmt.Appendf(nil, "log line %02d\n", i),
		})
		model = updated.(taskModel)
	}

	view := model.View()
	if got := strings.Count(view, "\n") + 1; got > model.height {
		t.Fatalf("rendered %d lines in a %d-row terminal", got, model.height)
	}

	updated, _ := model.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	model = updated.(taskModel)

	view = model.View()
	if got := strings.Count(view, "\n") + 1; got > model.height {
		t.Fatalf("rendered %d lines after resize to %d rows", got, model.height)
	}
	if !strings.Contains(view, "Progress") {
		t.Fatal("task panel heading disappeared after resize")
	}
}

func TestTaskModel_LogChunksArePartialOrComplete_PreserveAndScrollLogs(t *testing.T) {
	model := newTaskModel(make(chan struct{}))
	model.height = 12

	updated, _ := model.Update(outputMsg{data: []byte("first half")})
	model = updated.(taskModel)

	if len(model.logs) != 0 || model.pending != "first half" {
		t.Fatalf("partial log chunk was not retained: logs=%v pending=%q", model.logs, model.pending)
	}

	updated, _ = model.Update(outputMsg{data: []byte(" complete\nsecond line\n")})
	model = updated.(taskModel)

	if len(model.logs) != 2 ||
		model.logs[0] != "first half complete" ||
		model.logs[1] != "second line" {
		t.Fatalf("unexpected parsed log lines: %#v", model.logs)
	}

	updated, _ = model.Update(tea.KeyMsg{Type: tea.KeyUp})
	model = updated.(taskModel)

	if model.logScroll != 1 {
		t.Fatalf("up key did not scroll log viewport: %d", model.logScroll)
	}

	updated, _ = model.Update(tea.KeyMsg{Type: tea.KeyEnd})
	model = updated.(taskModel)

	if model.logScroll != 0 {
		t.Fatalf("end key did not return to latest logs: %d", model.logScroll)
	}
}

func TestMonitor_ContextContainsMonitorAndTaskIsBegunTwice_PreserveMonitorAndUpdateTask(t *testing.T) {
	monitor := NewMonitor(false)
	ctx := WithMonitor(context.Background(), monitor)

	if got := MonitorFromContext(ctx); got != monitor {
		t.Fatal("monitor was not preserved in context")
	}

	monitor.Begin("platform/kustomization/common", "waiting for Ready")
	monitor.Begin("platform/pipelinerun/build", "creating PipelineRun")
	monitor.Begin("platform/pipelinerun/build", "waiting for Succeeded")

	monitor.mu.Lock()
	defer monitor.mu.Unlock()

	if len(monitor.order) != 2 {
		t.Fatalf("expected two shared tasks without duplicate entries, got %d", len(monitor.order))
	}

	if got := monitor.tasks["platform/pipelinerun/build"].Detail; got != "waiting for Succeeded" {
		t.Fatalf("task was not updated in place: %q", got)
	}
}

func TestMonitor_CompletedTaskIsBegunAgain_RestartTask(t *testing.T) {
	monitor := NewMonitor(false)
	const taskName = "local/kustomization/common"
	monitor.Begin(taskName, "waiting for existence")
	monitor.Complete(taskName, nil)

	monitor.mu.Lock()
	monitor.tasks[taskName].Started = time.Time{}
	monitor.mu.Unlock()

	monitor.Begin(taskName, "waiting to be ready")

	monitor.mu.Lock()
	defer monitor.mu.Unlock()
	task := monitor.tasks[taskName]
	if task.State != "running" || task.Detail != "waiting to be ready" || task.Started.IsZero() || task.Err != nil {
		t.Fatalf("restarted task = %#v, want running with fresh state", task)
	}
}
