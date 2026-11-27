package desktop

import (
	"context"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/literallyJoel/stack-orchestrator/internal/editor"
)

// These methods run in the app rather than on the server: they show the
// user's own dialogs and editor. The rest of each service is in
// proxies_gen.go.

// PickFolder shows a folder picker.
func (p *SettingsService) PickFolder() (string, error) {
	return application.Get().Dialog.OpenFile().
		SetTitle("Choose your workspace folder").
		CanChooseDirectories(true).
		CanChooseFiles(false).
		PromptForSingleSelection()
}

// PickComposeFiles shows a file picker for compose files. A cancelled picker
// returns no files.
func (p *SettingsService) PickComposeFiles() ([]string, error) {
	paths, err := application.Get().Dialog.OpenFile().
		SetTitle("Choose compose files").
		CanChooseFiles(true).
		AddFilter("Compose files", "*.yml;*.yaml;*.json").
		PromptForMultipleSelection()
	if paths == nil {
		paths = []string{}
	}
	return paths, err
}

// OpenInVSCode opens a workspace folder in VS Code.
func (p *WorkspaceService) OpenInVSCode(path string) error {
	session, err := p.c.current(context.Background())
	if err != nil {
		return err
	}
	path, err = (&WorkspaceService{session}).EditorPath(path)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return editor.Open(ctx, path)
}
