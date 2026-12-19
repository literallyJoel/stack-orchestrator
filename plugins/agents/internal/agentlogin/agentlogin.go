// Package agentlogin runs an agent's own sign-in command and reports its link and
// code to the app, so sign-in happens inside Stack Orchestrator rather than in a
// Terminal. The command writes the credentials into the agent's managed home.
package agentlogin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/literallyJoel/stack-orchestrator/pkg/sysenv"
)

const Timeout = 10 * time.Minute

type State string

const (
	Starting  State = "starting"
	Waiting   State = "waiting"
	Done      State = "done"
	Failed    State = "failed"
	Cancelled State = "cancelled"
)

type Snapshot struct {
	Agent string `json:"agent"`
	State State  `json:"state"`
	// URL is the page the user approves the sign-in on.
	URL string `json:"url"`
	// Code is a one-time code to enter on that page, when the agent shows one.
	Code string `json:"code"`
	// NeedsCode is true when the agent waits for a code pasted back into the app.
	NeedsCode bool   `json:"needsCode"`
	Message   string `json:"message"`
}

type Spec struct {
	Agent  string
	Name   string
	Binary string
	Args   []string
	// Env is added to the environment, so the agent uses its managed home.
	Env []string
}

type session struct {
	manager *Manager
	input   sync.Mutex
	snap    Snapshot
	stdin   io.WriteCloser
	cancel  context.CancelFunc
}

// Manager runs at most one sign-in per agent.
type Manager struct {
	// Emit receives each change of a sign-in, in order.
	Emit func(Snapshot)

	mu       sync.Mutex
	closed   bool
	running  sync.WaitGroup
	sessions map[string]*session
	events   []loginEvent
	emitting bool
}

type loginEvent struct {
	session  *session
	snapshot Snapshot
}

var (
	urlPattern  = regexp.MustCompile(`https://[^\s"'<>]+`)
	codePattern = regexp.MustCompile(`\b[A-Z0-9]{4}-[A-Z0-9]{4,6}\b`)
	ansi        = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]")
	pastePrompt = regexp.MustCompile(`(?i)paste (the )?code`)
)

// Close stops all sign-ins and waits for their CLI processes to exit.
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	for _, s := range m.sessions {
		s.cancel()
	}
	m.mu.Unlock()
	m.running.Wait()
}

// Start runs the sign-in and returns its first snapshot. A sign-in already running
// for the agent is cancelled first.
func (m *Manager) Start(parent context.Context, spec Spec) (Snapshot, error) {
	ctx, cancel := context.WithTimeout(parent, Timeout)
	cmd := sysenv.Command(ctx, "", spec.Env, spec.Binary, spec.Args...)
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		cancel()
		return Snapshot{}, context.Canceled
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		m.mu.Unlock()
		cancel()
		return Snapshot{}, err
	}
	context.AfterFunc(ctx, func() { _ = stdin.Close() })
	s := &session{manager: m, stdin: stdin, cancel: cancel, snap: Snapshot{Agent: spec.Agent, State: Starting}}
	if m.sessions == nil {
		m.sessions = map[string]*session{}
	}
	if old := m.sessions[spec.Agent]; old != nil {
		old.cancel()
	}
	m.sessions[spec.Agent] = s
	m.enqueue(s)
	m.running.Add(1)
	m.mu.Unlock()

	wait, err := sysenv.StartOutput(cmd, scanLoginOutput, s.readLine)
	if err != nil {
		defer m.running.Done()
		cancel()
		s.set(func(snap *Snapshot) {
			snap.State = Failed
			snap.Message = fmt.Sprintf("could not start %s: %v", spec.Name, err)
		})
		return s.get(), nil
	}
	go func() {
		defer m.running.Done()
		err := wait()
		cancel()
		s.set(func(snap *Snapshot) {
			switch {
			case ctx.Err() == context.DeadlineExceeded:
				snap.State = Failed
				snap.Message = "The sign-in timed out. Start it again."
			case err != nil:
				snap.State = Failed
				if snap.Message == "" {
					snap.Message = "The sign-in did not finish."
				}
			default:
				snap.State = Done
				snap.Message = ""
			}
			snap.NeedsCode = false
		})
	}()
	return s.get(), nil
}

func (m *Manager) Submit(agent, code string) error {
	s := m.session(agent)
	if s == nil {
		return errors.New("no sign-in is running for this agent")
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return errors.New("paste the code first")
	}
	if !s.input.TryLock() {
		return errors.New("this sign-in is already checking a code")
	}
	defer s.input.Unlock()
	if snap := s.get(); snap.State != Waiting || !snap.NeedsCode {
		return errors.New("this sign-in is not waiting for a code")
	}
	if _, err := io.WriteString(s.stdin, code+"\n"); err != nil {
		return err
	}
	s.set(func(snap *Snapshot) {
		snap.NeedsCode = false
		snap.Message = "Checking the code…"
	})
	return nil
}

func (m *Manager) Cancel(agent string) {
	s := m.session(agent)
	if s == nil {
		return
	}
	s.set(func(snap *Snapshot) {
		snap.State = Cancelled
		snap.NeedsCode = false
		snap.Message = "Sign-in cancelled."
	})
	s.cancel()
}

func (m *Manager) session(agent string) *session {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessions[agent]
}

func (s *session) get() Snapshot {
	s.manager.mu.Lock()
	defer s.manager.mu.Unlock()
	return s.snap
}

func (s *session) set(f func(*Snapshot)) {
	m := s.manager
	m.mu.Lock()
	defer m.mu.Unlock()
	before := s.snap
	if m.sessions[before.Agent] != s || (before.State != Starting && before.State != Waiting) {
		return
	}
	f(&s.snap)
	if s.snap != before {
		m.enqueue(s)
	}
}

// enqueue runs under the state lock, so delivery follows the order of state
// changes. The publisher releases the lock before invoking the app.
func (m *Manager) enqueue(s *session) {
	if m.Emit == nil {
		return
	}
	m.events = append(m.events, loginEvent{s, s.snap})
	if !m.emitting {
		m.emitting = true
		go m.publish()
	}
}

func (m *Manager) publish() {
	for {
		m.mu.Lock()
		if len(m.events) == 0 {
			m.events = nil
			m.emitting = false
			m.mu.Unlock()
			return
		}
		event := m.events[0]
		m.events = m.events[1:]
		current := m.sessions[event.snapshot.Agent] == event.session
		m.mu.Unlock()
		if current {
			m.Emit(event.snapshot)
		}
	}
}

func (s *session) readLine(raw string) {
	line := strings.TrimSpace(ansi.ReplaceAllString(raw, ""))
	if line == "" {
		return
	}
	s.set(func(snap *Snapshot) {
		if u := urlPattern.FindString(line); u != "" && snap.URL == "" {
			snap.URL = strings.TrimRight(u, ".,)")
			snap.State = Waiting
		}
		if c := codePattern.FindString(line); c != "" && snap.Code == "" && !strings.Contains(line, "http") {
			snap.Code = c
			snap.State = Waiting
		}
		if pastePrompt.MatchString(line) {
			snap.NeedsCode = true
			snap.State = Waiting
			snap.Message = "Paste the code from the browser below."
		}
	})
}

// Claude Code waits for stdin without a newline after its paste prompt.
// Keep buffering other partial lines so links and device codes stay intact.
func scanLoginOutput(data []byte, atEOF bool) (int, []byte, error) {
	for i, b := range data {
		if b == '\n' || b == '\r' {
			return i + 1, data[:i], nil
		}
	}
	if len(data) > 0 && (atEOF || pastePrompt.Match(data)) {
		return len(data), data, nil
	}
	return 0, nil, nil
}
