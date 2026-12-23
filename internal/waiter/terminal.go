package waiter

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/nguiland/cluster-toolkit/internal/config"
	"github.com/nguiland/cluster-toolkit/internal/logx"

	tea "github.com/charmbracelet/bubbletea"
)

type Task struct {
	Name, Detail, State string
	Started             time.Time
	Err                 error
}

// Monitor owns progress task state and the lifetime of the
// alternate-screen dashboard. Logs are kept independently of the visible tail so every byte can
// be replayed to the normal terminal when the dashboard exits.
type Monitor struct {
	mu       sync.Mutex
	tasks    map[string]*Task
	order    []string
	logs     bytes.Buffer
	enabled  bool
	plain    bool
	animated bool
	closed   bool
	program  *tea.Program
	done     chan struct{}
	ready    chan struct{}
	start    sync.Once
}

func NewMonitor(enabled bool) *Monitor {
	return &Monitor{tasks: map[string]*Task{}, done: make(chan struct{}), ready: make(chan struct{}), enabled: enabled}
}

type monitorContextKey struct{}

// WithMonitor attaches one monitor to an entire CLI operation so waiters and
// other tracked operations share the same dashboard.
func WithMonitor(ctx context.Context, monitor *Monitor) context.Context {
	return context.WithValue(ctx, monitorContextKey{}, monitor)
}

func MonitorFromContext(ctx context.Context) *Monitor {
	monitor, _ := ctx.Value(monitorContextKey{}).(*Monitor)
	return monitor
}

// Begin starts a task, restarts a completed task, or updates an already-running
// task. This lets callers show setup work before entering the polling phase
// without creating duplicates.
func (m *Monitor) Begin(name, detail string) {
	m.mu.Lock()
	t := m.tasks[name]
	if t != nil {
		if t.State != "running" {
			t.State = "running"
			t.Started = time.Now()
			t.Err = nil
		}
		t.Detail = detail
		snapshot := *t
		animated, plain := m.animated, m.plain
		m.mu.Unlock()
		if animated {
			m.send(taskChangedMsg{task: snapshot})
		} else if plain {
			m.printPlain(name)
		}
		return
	}
	m.mu.Unlock()
	m.Add(name, detail)
}

func (m *Monitor) Add(name, detail string) {
	m.mu.Lock()
	if _, exists := m.tasks[name]; !exists {
		m.order = append(m.order, name)
	}
	t := &Task{Name: name, Detail: detail, State: "running", Started: time.Now()}
	m.tasks[name] = t
	snapshot := *t
	m.mu.Unlock()
	m.startUI()
	m.mu.Lock()
	animated, plain := m.animated, m.plain
	m.mu.Unlock()
	if animated {
		m.send(taskChangedMsg{task: snapshot})
	} else if plain {
		m.printPlain(name)
	}
}

func (m *Monitor) Update(name, detail string) {
	m.mu.Lock()
	t := m.tasks[name]
	if t != nil {
		t.Detail = detail
	}
	animated, plain := m.animated, m.plain
	var snapshot Task
	if t != nil {
		snapshot = *t
	}
	m.mu.Unlock()
	if t == nil {
		return
	}
	if animated {
		m.send(taskChangedMsg{task: snapshot})
	} else if plain {
		m.printPlain(name)
	}
}

func (m *Monitor) Complete(name string, err error) {
	m.mu.Lock()
	t := m.tasks[name]
	if t != nil {
		t.Err = err
		if err != nil {
			t.State = "failed"
		} else {
			t.State = "succeeded"
		}
	}
	animated, plain := m.animated, m.plain
	var snapshot Task
	if t != nil {
		snapshot = *t
	}
	m.mu.Unlock()
	if t == nil {
		return
	}
	if animated {
		m.send(taskChangedMsg{task: snapshot})
	} else if plain {
		m.printPlain(name)
	}
}

func (m *Monitor) startUI() {
	m.start.Do(func() {
		if !m.enabled {
			return
		}
		if !isInteractiveTerminal() {
			m.mu.Lock()
			m.plain = true
			m.mu.Unlock()
			return
		}

		model := newTaskModel(m.ready)
		p := tea.NewProgram(model, tea.WithAltScreen(), tea.WithInput(os.Stdin))
		m.mu.Lock()
		m.program = p
		m.mu.Unlock()

		// outputSink is called while logx serializes writes. It only records and
		// enqueues bytes; rendering remains exclusively owned by Bubble Tea.
		logx.SetOutputSink(func(chunk []byte) {
			copyOfChunk := append([]byte(nil), chunk...)
			m.mu.Lock()
			_, _ = m.logs.Write(copyOfChunk)
			m.mu.Unlock()
			p.Send(outputMsg{data: copyOfChunk})
		})

		go func() {
			_, _ = p.Run()
			logx.SetOutputSink(nil)
			m.mu.Lock()
			m.animated = false
			m.mu.Unlock()
			close(m.done)
		}()

		select {
		case <-m.ready:
			m.mu.Lock()
			m.animated = true
			m.mu.Unlock()
		case <-m.done:
			m.mu.Lock()
			m.program = nil
			m.plain = true
			m.mu.Unlock()
		case <-time.After(5 * time.Second):
			p.Kill()
			<-m.done
			m.mu.Lock()
			m.program = nil
			m.plain = true
			m.mu.Unlock()
		}
	})
}

func isInteractiveTerminal() bool {
	term := os.Getenv(config.EnvTerm)
	if term == "" || term == "dumb" {
		return false
	}
	out, e1 := os.Stdout.Stat()
	in, e2 := os.Stdin.Stat()
	return e1 == nil && e2 == nil && out.Mode()&os.ModeCharDevice != 0 && in.Mode()&os.ModeCharDevice != 0
}

func (m *Monitor) send(msg tea.Msg) {
	m.mu.Lock()
	p := m.program
	m.mu.Unlock()
	if p != nil {
		p.Send(msg)
	}
}

func (m *Monitor) printPlain(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.tasks[name]
	if t == nil {
		return
	}
	icon := "…"
	switch t.State {
	case "succeeded":
		icon = "✓"
	case "failed":
		icon = "✗"
	}
	line := fmt.Sprintf("%s %s %s [%s]", icon, t.Name, t.State, t.Detail)
	if t.State == "running" {
		line += fmt.Sprintf(" (%s)", time.Since(t.Started).Round(time.Second))
	}
	fmt.Fprintln(os.Stdout, line)
}

func (m *Monitor) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	p, animated := m.program, m.animated
	m.mu.Unlock()
	if animated && p != nil {
		p.Send(quitMsg{})
		<-m.done
	}
	// Restore normal stdout/stderr routing before replay. RunMany has joined
	// all PipelineRun workers before its deferred Close, so no task writes are
	// expected after this point.
	logx.SetOutputSink(nil)
	m.mu.Lock()
	captured := append([]byte(nil), m.logs.Bytes()...)
	m.mu.Unlock()
	if len(captured) > 0 {
		_, _ = os.Stdout.Write(captured)
	}
}

type taskChangedMsg struct{ task Task }
type outputMsg struct{ data []byte }
type tickMsg time.Time
type readyMsg struct{}
type quitMsg struct{}
type taskModel struct {
	tasks         map[string]Task
	order         []string
	logs          []string
	pending       string
	logScroll     int
	width, height int
	frame         int
	ready         chan struct{}
	readyOnce     *sync.Once
}

var _ tea.Model = taskModel{}

func newTaskModel(ready chan struct{}) taskModel {
	return taskModel{tasks: map[string]Task{}, width: 80, height: 24, ready: ready, readyOnce: &sync.Once{}}
}

func (m taskModel) Init() tea.Cmd {
	return tea.Batch(func() tea.Msg { return readyMsg{} }, spinnerTick())
}

func spinnerTick() tea.Cmd {
	return tea.Tick(110*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m taskModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case readyMsg:
		m.readyOnce.Do(func() { close(m.ready) })
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case taskChangedMsg:
		if _, ok := m.tasks[msg.task.Name]; !ok {
			m.order = append(m.order, msg.task.Name)
		}
		m.tasks[msg.task.Name] = msg.task
	case outputMsg:
		chunk := strings.ReplaceAll(string(msg.data), "\r\n", "\n")
		chunk = strings.ReplaceAll(chunk, "\r", "\n")
		m.pending += chunk
		parts := strings.Split(m.pending, "\n")
		m.pending = parts[len(parts)-1]
		if len(parts) > 1 {
			m.logs = append(m.logs, parts[:len(parts)-1]...)
		}
	case tickMsg:
		m.frame++
		return m, spinnerTick()
	case quitMsg:
		return m, tea.Quit
	case tea.KeyMsg:
		switch msg.String() {
		case "up":
			m.logScroll++
		case "down":
			if m.logScroll > 0 {
				m.logScroll--
			}
		case "pgup":
			m.logScroll += 10
		case "pgdown":
			m.logScroll -= 10
			if m.logScroll < 0 {
				m.logScroll = 0
			}
		case "end":
			m.logScroll = 0
		case "ctrl+c":
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m taskModel) View() string {
	frames := [...]string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	w := max(m.width, 12)
	h := max(m.height, 5)

	// Keep the complete frame within the current terminal height. When there
	// are more tasks than fit, show the newest task rows; task state remains in
	// the model and reappears as the terminal is enlarged.
	taskRows := max(min(len(m.order)+1, h/2), 2) // heading plus task rows
	logRows := max(h-taskRows-2, 0)              // heading plus content, one separator, task area

	var b strings.Builder
	b.WriteString("Application logs (↑/↓ or PgUp/PgDn to scroll, End for latest)\n")
	visibleLogs := m.logs
	if m.pending != "" {
		visibleLogs = append(append([]string(nil), m.logs...), m.pending)
	}
	logEnd := max(len(visibleLogs)-m.logScroll, 0)
	logStart := max(logEnd-logRows, 0)
	for _, line := range visibleLogs[logStart:logEnd] {
		b.WriteString(truncateCells(line, w))
		b.WriteByte('\n')
	}
	for i := logEnd - logStart; i < logRows; i++ {
		b.WriteByte('\n')
	}
	b.WriteByte('\n')
	b.WriteString("Progress")
	visibleTasks := taskRows - 1
	taskStart := max(len(m.order)-visibleTasks, 0)
	for _, name := range m.order[taskStart:] {
		t := m.tasks[name]
		icon := frames[m.frame%len(frames)]
		switch t.State {
		case "succeeded":
			icon = "✓"
		case "failed":
			icon = "✗"
		}
		line := fmt.Sprintf("%s %-28s %-9s [%s]", icon, t.Name, t.State, t.Detail)
		if t.State == "running" {
			line += fmt.Sprintf(" (%s)", time.Since(t.Started).Round(time.Second))
		}
		b.WriteByte('\n')
		b.WriteString(truncateCells(line, w))
	}
	return b.String()
}

func truncateCells(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= width {
		return s
	}
	if width == 1 {
		return "…"
	}
	r := []rune(s)
	return string(r[:width-1]) + "…"
}
