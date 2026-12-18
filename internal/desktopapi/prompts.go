package desktopapi

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"sync"

	"github.com/literallyJoel/stack-orchestrator/internal/secret"
)

// The kinds of prompt. Confirm and HostKey are answered "yes" or cancelled.
const (
	Text    = "text"
	Secret  = "secret"
	Confirm = "confirm"
	HostKey = "hostKey"
)

var kinds = []string{Text, Secret, Confirm, HostKey}

// Prompt is a question for the user.
type Prompt struct {
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	Message string `json:"message"`
}

// Pending is a prompt waiting for the user's answer, as the app's UI shows it.
type Pending struct {
	ID string `json:"id"`
	// Plugin is the name of the plugin that asked, or "" when the app did.
	Plugin string `json:"plugin"`
	Prompt
}

// Prompts holds the prompts waiting for the user, the app's own and the
// desktop parts', oldest first.
type Prompts struct {
	changed func([]Pending)

	changing sync.Mutex // held while the list changes and changed runs, so changes arrive in order
	mu       sync.Mutex
	waiting  []*waiting
}

type waiting struct {
	Pending
	answer chan *secret.Value // nil when cancelled
}

// NewPrompts returns no prompts, and calls changed with every prompt waiting
// after each one is asked or ends.
func NewPrompts(changed func([]Pending)) *Prompts { return &Prompts{changed: changed} }

// Ask shows the prompt and waits for the user: it returns the answer, or nil
// when the user cancels. Every answer is a secret.Value, so none shows in a log
// or an error. The prompt ends with ctx.
func (p *Prompts) Ask(ctx context.Context, plugin string, prompt Prompt) (*secret.Value, error) {
	w := &waiting{Pending: Pending{ID: rand.Text(), Plugin: plugin, Prompt: prompt}, answer: make(chan *secret.Value, 1)}
	p.update(func(list []*waiting) []*waiting { return append(list, w) })
	defer p.update(func(list []*waiting) []*waiting {
		return slices.DeleteFunc(list, func(x *waiting) bool { return x == w })
	})
	select {
	case answer := <-w.answer:
		return answer, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Answer gives the user's answer to the prompt.
func (p *Prompts) Answer(id string, answer secret.Value) error { return p.reply(id, &answer) }

// Cancel ends the prompt without an answer.
func (p *Prompts) Cancel(id string) error { return p.reply(id, nil) }

func (p *Prompts) reply(id string, answer *secret.Value) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := slices.IndexFunc(p.waiting, func(w *waiting) bool { return w.ID == id })
	if i < 0 {
		return errors.New("this prompt is no longer waiting for an answer")
	}
	select {
	case p.waiting[i].answer <- answer:
		return nil
	default:
		return errors.New("this prompt was already answered")
	}
}

// Pending returns the prompts waiting for the user, oldest first.
func (p *Prompts) Pending() []Pending {
	p.mu.Lock()
	defer p.mu.Unlock()
	list := make([]Pending, len(p.waiting))
	for i, w := range p.waiting {
		list[i] = w.Pending
	}
	return list
}

func (p *Prompts) update(change func([]*waiting) []*waiting) {
	p.changing.Lock()
	defer p.changing.Unlock()
	p.mu.Lock()
	p.waiting = change(p.waiting)
	p.mu.Unlock()
	if p.changed != nil {
		p.changed(p.Pending())
	}
}
