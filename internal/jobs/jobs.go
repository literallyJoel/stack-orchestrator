// Package jobs runs long operations (compose, git, docker logs) with
// cancellation, bounded output buffers, and live events for the UI.
package jobs

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/sysenv"
)

type Status string

const (
	Running   Status = "running"
	Succeeded Status = "succeeded"
	Failed    Status = "failed"
	Cancelled Status = "cancelled"
)

const maxLines = 5000

type Info struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Status    Status    `json:"status"`
	StartedAt time.Time `json:"startedAt"`
	EndedAt   time.Time `json:"endedAt"`
	Error     string    `json:"error,omitempty"`
}

type Func func(ctx context.Context, log func(line string)) error

type idKey struct{}

// ID returns the ID of the job whose Func was given ctx, so the job can hand
// it to a plugin that writes into its output.
func ID(ctx context.Context) string {
	id, _ := ctx.Value(idKey{}).(string)
	return id
}

// WithID returns ctx for work done inside the job with the given ID that its
// Func did not start, such as work a plugin asks the core for in its own job.
func WithID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, idKey{}, id)
}

// Events a manager publishes: each change of a job's state, with its Info, and
// new output from a job, with an Output naming it. Output is published at most
// every outputDelay per job, so a chatty job cannot flood the UI.
const (
	UpdateEvent = "job:update"
	OutputEvent = "job:output"
)

type Output struct {
	ID string `json:"id"`
}

const outputDelay = 200 * time.Millisecond

type Emit func(name string, data any)

type job struct {
	info          Info
	lines         []string
	cancel        context.CancelFunc
	outputPending bool
	done          chan struct{}
}

// Manager owns all jobs for the app lifetime.
type Manager struct {
	emit     Emit
	mu       sync.Mutex
	jobs     map[string]*job
	seq      int
	stopping bool
}

func NewManager(emit Emit) *Manager {
	if emit == nil {
		emit = func(string, any) {}
	}
	return &Manager{emit: emit, jobs: map[string]*job{}}
}

// Start runs fn in the background and returns the job's initial state.
func (m *Manager) Start(title string, fn Func) Info {
	return m.StartWithCompletion(title, fn, nil)
}

func (m *Manager) StartWithCompletion(title string, fn Func, completed func(Info)) Info {
	m.mu.Lock()
	m.seq++
	id := fmt.Sprintf("job-%d", m.seq)
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), idKey{}, id))
	j := &job{info: Info{ID: id, Title: title, Status: Running, StartedAt: time.Now()}, cancel: cancel, done: make(chan struct{})}
	m.jobs[id] = j
	info := j.info
	stopping := m.stopping
	m.mu.Unlock()
	m.emit(UpdateEvent, info)

	go func() {
		var err error
		if stopping {
			cancel()
			err = context.Canceled
		} else {
			err = fn(ctx, func(line string) { m.append(id, line) })
		}
		m.mu.Lock()
		j.info.EndedAt = time.Now()
		switch {
		case err == nil:
			j.info.Status = Succeeded
		case errors.Is(ctx.Err(), context.Canceled):
			j.info.Status = Cancelled
			j.info.Error = "cancelled"
		default:
			j.info.Status = Failed
			j.info.Error = err.Error()
		}
		final := j.info
		m.mu.Unlock()
		cancel()
		m.emit(UpdateEvent, final)
		if completed != nil {
			completed(final)
		}
		// Waiters resume only once the job has said it finished, so they
		// never race its completion work.
		close(j.done)
	}()
	return info
}

func (m *Manager) append(id, line string) {
	m.mu.Lock()
	j := m.jobs[id]
	if len(j.lines) >= maxLines {
		j.lines = j.lines[1:]
	}
	j.lines = append(j.lines, line)
	tell := !j.outputPending
	j.outputPending = true
	m.mu.Unlock()
	if tell {
		time.AfterFunc(outputDelay, func() {
			m.mu.Lock()
			j.outputPending = false
			m.mu.Unlock()
			m.emit(OutputEvent, Output{ID: id})
		})
	}
}

// Log adds a line to a running job's output from outside its function, as a
// plugin does for a job it runs.
func (m *Manager) Log(id, line string) error {
	m.mu.Lock()
	j, ok := m.jobs[id]
	running := ok && j.info.Status == Running
	m.mu.Unlock()
	if !running {
		return fmt.Errorf("the job %s is not running", id)
	}
	m.append(id, line)
	return nil
}

// List returns jobs, newest first.
func (m *Manager) List() []Info {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Info, 0, len(m.jobs))
	for _, j := range m.jobs {
		out = append(out, j.info)
	}
	sort.Slice(out, func(i, k int) bool { return out[i].StartedAt.After(out[k].StartedAt) })
	return out
}

func (m *Manager) Info(id string) (Info, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j, ok := m.jobs[id]; ok {
		return j.info, nil
	}
	return Info{}, fmt.Errorf("unknown job %q", id)
}

func (m *Manager) Output(id string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok {
		return nil, fmt.Errorf("unknown job %q", id)
	}
	// Never nil: a nil slice is sent as null, and a job that printed nothing
	// must still read as an empty list.
	return append([]string{}, j.lines...), nil
}

// Wait returns a job's state once it has ended, or its state so far when ctx
// ends first.
func (m *Manager) Wait(ctx context.Context, id string) (Info, error) {
	m.mu.Lock()
	j, ok := m.jobs[id]
	m.mu.Unlock()
	if !ok {
		return Info{}, fmt.Errorf("unknown job %q", id)
	}
	select {
	case <-j.done:
	case <-ctx.Done():
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return j.info, nil
}

func (m *Manager) Cancel(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok {
		return fmt.Errorf("unknown job %q", id)
	}
	if j.info.Status == Running {
		j.cancel()
	}
	return nil
}

// Shutdown cancels all jobs before waiting for their cleanup. Requests already
// in flight can still start a job during shutdown, so reject its work too.
func (m *Manager) Shutdown(ctx context.Context) error {
	m.mu.Lock()
	m.stopping = true
	var pending []<-chan struct{}
	for _, j := range m.jobs {
		if j.info.Status == Running {
			j.cancel()
			pending = append(pending, j.done)
		}
	}
	m.mu.Unlock()
	for _, done := range pending {
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// Command returns a Func that runs an external command in dir with the tools'
// environment and extra KEY=VALUE entries, streaming stdout and stderr line by
// line. The whole process group is signalled on cancel so child processes also
// stop.
func Command(dir string, extraEnv []string, name string, args ...string) Func {
	return command(dir, extraEnv, name, args, false)
}

// OutputCommand streams only stdout for jobs whose output is consumed as data.
// Keep the end of stderr for failed runs, without echoing the arguments.
func OutputCommand(dir string, extraEnv []string, name string, args ...string) Func {
	return command(dir, extraEnv, name, args, true)
}

type diagnosticTail []byte

func (d *diagnosticTail) Write(p []byte) (int, error) {
	const limit = 4096
	n := len(p)
	p = p[max(0, n-limit):]
	keep := min(len(*d), limit-len(p))
	*d = append((*d)[:0], (*d)[len(*d)-keep:]...)
	*d = append(*d, p...)
	return n, nil
}

func command(dir string, extraEnv []string, name string, args []string, stdoutOnly bool) Func {
	return func(ctx context.Context, log func(string)) error {
		cmd := sysenv.Command(ctx, dir, extraEnv, name, args...)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error {
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		}
		var diagnostic diagnosticTail
		if stdoutOnly {
			cmd.Stderr = &diagnostic
		} else {
			log(fmt.Sprintf("$ %s %v", name, args))
		}
		wait, err := sysenv.StartOutput(cmd, bufio.ScanLines, log)
		if err != nil {
			return err
		}
		err = wait()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if reason := strings.TrimSpace(string(diagnostic)); reason != "" {
				return fmt.Errorf("%s exited: %w: %s", name, err, reason)
			}
			return fmt.Errorf("%s exited: %w", name, err)
		}
		return nil
	}
}

func LogLines(out string, log func(string)) {
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if l != "" {
			log(l)
		}
	}
}
