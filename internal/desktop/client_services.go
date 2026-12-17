package desktop

import (
	"context"
	"errors"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/editor"
	"github.com/literallyJoel/stack-orchestrator/internal/shell"
	"github.com/literallyJoel/stack-orchestrator/internal/store"
)

// These methods run in the app rather than on the server: they show the
// user's own dialogs, terminal, editor, browser and clipboard. The rest of
// each service is in proxies_gen.go. Each dialog is attached to the app's
// window, or Linux window managers may open it behind the window.

// PickFolder shows a folder picker. It is for a server on this computer; for a
// remote server, the UI browses the server's files with FilesService.
func (p *SettingsService) PickFolder() (string, error) {
	if !p.c.State().Local {
		return "", errors.New("choose a folder on the server with the file browser")
	}
	return application.Get().Dialog.OpenFile().
		AttachToWindow(application.Get().Window.Current()).
		SetTitle("Choose your workspace folder").
		CanChooseDirectories(true).
		CanChooseFiles(false).
		PromptForSingleSelection()
}

// PickComposeFiles shows a file picker for compose files. A cancelled picker
// returns no files.
func (p *SettingsService) PickComposeFiles() ([]string, error) {
	if !p.c.State().Local {
		return nil, errors.New("choose files on the server with the file browser")
	}
	paths, err := application.Get().Dialog.OpenFile().
		AttachToWindow(application.Get().Window.Current()).
		SetTitle("Choose compose files").
		CanChooseFiles(true).
		AddFilter("Compose files", "*.yml;*.yaml;*.json").
		PromptForMultipleSelection()
	if paths == nil {
		paths = []string{}
	}
	return paths, err
}

// Export saves a shareable settings file on this computer. Cancelling leaves
// the filesystem untouched.
func (p *SettingsService) Export(includeAutomation bool) (bool, error) {
	session, err := p.c.current(context.Background())
	if err != nil {
		return false, err
	}
	data, err := (&SettingsService{session}).ExportData(includeAutomation)
	if err != nil {
		return false, err
	}
	path, err := application.Get().Dialog.SaveFile().
		AttachToWindow(application.Get().Window.Current()).
		SetButtonText("Export").
		SetMessage("Save a JSON copy of the workspace settings for sharing.").
		SetFilename("orchestrator-workspace.json").
		AddFilter("JSON files", "*.json").
		CanCreateDirectories(true).
		PromptForSingleSelection()
	if err != nil || path == "" {
		return false, err
	}
	root, err := config.ReadWorkspace(session.appDir)
	if err != nil {
		return false, err
	}
	if path, err = config.ExportDestination(root, session.appDir, path); err != nil {
		return false, err
	}
	return true, store.WriteFile(path, []byte(data), 0o600)
}

// OpenInEditor opens a workspace folder in the chosen editor, on this computer
// or, for a remote server, at the address its transport gives.
func (p *WorkspaceService) OpenInEditor(path string) error {
	session, err := p.c.current(context.Background())
	if err != nil {
		return err
	}
	path, err = (&WorkspaceService{session}).EditorPath(path)
	if err != nil {
		return err
	}
	id := editor.Choose(loadClientSettings(session.appDir).Editor).ID
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if session.state.Local {
		return editor.Open(ctx, id, path)
	}
	address, err := session.editorAddress(ctx, id)
	if err != nil {
		return err
	}
	return editor.OpenRemote(ctx, id, address, path)
}

// OpenTerminal opens a terminal window running a shell command line on the
// server, through its transport when the server is remote, for the UI SDK's
// openTerminal.
func (p *PluginService) OpenTerminal(command string) error {
	session, err := p.c.current(context.Background())
	if err != nil {
		return err
	}
	if !session.state.Local {
		ctx, cancel := context.WithTimeout(context.Background(), callWait)
		defer cancel()
		argv, err := session.transport.TerminalCommand(ctx, session.state.Target.Settings, command)
		if err != nil {
			return err
		}
		command = shell.Join(argv)
	}
	return openTerminal(command)
}
