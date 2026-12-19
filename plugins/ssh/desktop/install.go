package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/desktopapi"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/serverinstall"
	"github.com/literallyJoel/stack-orchestrator/pkg/shell"
)

const defaultInstallDir = "~/.local/bin"

// checkCommand prints "missing: <tool>" for each tool the server needs on its
// host that the host lacks. Compose is a plugin of docker, so it is only
// checked when docker is there.
const checkCommand = `if command -v docker >/dev/null 2>&1; then docker compose version >/dev/null 2>&1 || echo missing: compose; else echo missing: docker; fi
command -v git >/dev/null 2>&1 || echo missing: git`

var howToInstall = map[string]string{
	"docker":  "Docker is not installed. Install Docker Engine (https://docs.docker.com/engine/install/) and add this user to the docker group.",
	"compose": "Docker Compose is missing (docker compose version fails). Install the Compose plugin (https://docs.docker.com/compose/install/linux/), such as the docker-compose-plugin package.",
	"git":     "git is not installed. Install it with the host's package manager, such as apt install git.",
}

type installResult struct {
	// Missing lists what the host lacks and how to install it. When it is not
	// empty, nothing was installed.
	Missing []string `json:"missing,omitempty"`
	// Command is the server command that runs the installed server, for the
	// saved server to use.
	Command string `json:"command,omitempty"`
}

// InstallServer puts the server on the host, for a host where connecting
// failed because the server command is not found. It reports progress as
// installProgress events.
func (t sshTransport) InstallServer(ctx context.Context, raw json.RawMessage) (installResult, error) {
	s, err := resolve(raw)
	if err != nil {
		return installResult{}, err
	}
	return installServer(ctx, t.app, s.run, t.progress)
}

// installServer checks that the host can run the server, asks where to put
// it, installs it there and sets it up as a service. A host that lacks
// something gets no part of that.
func installServer(ctx context.Context, app caller, run serverinstall.Runner, progress func(line string)) (installResult, error) {
	progress("Checking the host…")
	missing, err := missingTools(ctx, run)
	if err != nil {
		return installResult{}, err
	}
	// The platform check does not depend on where the server goes.
	if _, _, err := serverinstall.Platform(ctx, run, serverWord(defaultInstallDir), true); err != nil {
		missing = append(missing, err.Error())
	}
	if len(missing) > 0 {
		return installResult{Missing: missing}, nil
	}

	dir, err := askInstallDir(ctx, app)
	if err != nil {
		return installResult{}, err
	}
	var build desktopapi.ServerBuild
	if err := app.Call(ctx, "server.build", &build); err != nil {
		return installResult{}, err
	}
	command := serverWord(dir)
	progress("Installing the server in " + dir + "…")
	if err := serverinstall.Install(ctx, run, command, build, true); err != nil {
		return installResult{}, err
	}
	progress("Setting the server up to run at login…")
	out, err := runInstallStep(ctx, run, command+" install-service")
	if err != nil {
		return installResult{}, fmt.Errorf("the server is installed in %s, but setting it up as a service failed: %w. Run `%s install-service` on the host", dir, err, command)
	}
	progress(out)
	return installResult{Command: command}, nil
}

// A remote command can fail even when SSH delivered it successfully.
func runInstallStep(ctx context.Context, run serverinstall.Runner, command string) (string, error) {
	r, err := run(ctx, command, nil)
	if err != nil {
		return "", err
	}
	if r.ExitCode != 0 {
		return "", errors.New(cmp.Or(strings.TrimSpace(r.Stderr), fmt.Sprintf("the command exited with status %d", r.ExitCode)))
	}
	return strings.TrimSpace(r.Stdout), nil
}

func missingTools(ctx context.Context, run serverinstall.Runner) ([]string, error) {
	out, err := runInstallStep(ctx, run, checkCommand)
	if err != nil {
		return nil, err
	}
	// The login shell may print a greeting first.
	var missing []string
	for line := range strings.Lines(out) {
		if tool, ok := strings.CutPrefix(strings.TrimSpace(line), "missing: "); ok && howToInstall[tool] != "" {
			missing = append(missing, howToInstall[tool])
		}
	}
	return missing, nil
}

func askInstallDir(ctx context.Context, app caller) (string, error) {
	var answer *string
	err := app.Call(ctx, "prompt.ask", &answer, desktopapi.Prompt{
		Kind:    desktopapi.Text,
		Title:   "Install the server",
		Message: "Which folder on the host should the server program go in? Leave empty for " + defaultInstallDir + ".",
	})
	if err != nil {
		return "", err
	}
	if answer == nil {
		return "", errors.New("installing the server was cancelled")
	}
	dir := strings.TrimRight(strings.TrimSpace(*answer), "/")
	switch {
	case dir == "":
		return defaultInstallDir, nil
	case !strings.HasPrefix(dir, "/") && !strings.HasPrefix(dir, "~/"):
		return "", fmt.Errorf("%q is not a folder: start it with / or ~/", dir)
	case strings.ContainsAny(dir, "\r\n"):
		return "", errors.New("the folder must be one line")
	}
	return dir, nil
}

// serverWord is the shell word for the server in dir, which the host's shell
// expands a leading ~ in.
func serverWord(dir string) string {
	path := dir + "/" + defaultServerCommand
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return "~/" + shell.Quote(rest)
	}
	return shell.Quote(path)
}
