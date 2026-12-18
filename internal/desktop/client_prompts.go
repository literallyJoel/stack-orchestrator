package desktop

import (
	"github.com/literallyJoel/stack-orchestrator/internal/desktopapi"
	"github.com/literallyJoel/stack-orchestrator/internal/secret"
)

// promptsEvent sends the UI the prompts waiting for the user, oldest first,
// after each change.
const promptsEvent = "prompts:changed"

// PromptService answers the questions desktop parts ask the user with the
// desktop API's prompt.ask, such as the ssh plugin's passphrases and host keys.
type PromptService struct{ prompts *desktopapi.Prompts }

// Pending returns the prompts waiting for the user, oldest first.
func (s *PromptService) Pending() []desktopapi.Pending { return s.prompts.Pending() }

// Answer answers the prompt. The answer goes only to whoever asked.
func (s *PromptService) Answer(id, answer string) error {
	return s.prompts.Answer(id, secret.New(answer))
}

// Cancel ends the prompt without an answer.
func (s *PromptService) Cancel(id string) error { return s.prompts.Cancel(id) }
