// Package editor opens worktrees in the user's code editor, VS Code or Zed, on
// this computer or on a remote server, at the address its transport gives.
package editor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/literallyJoel/stack-orchestrator/internal/sysenv"
)

// Editor IDs.
const (
	VSCode = "vscode"
	Zed    = "zed"
)

// Editor is a supported editor and whether this computer has it.
type Editor struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Installed   bool   `json:"installed"`
	DownloadURL string `json:"downloadUrl"`
}

type definition struct {
	id, name, download string
	// commands are looked up on the PATH, in order.
	commands []string
	// paths are where installers put the command when it is not on the PATH.
	paths func(home string) []string
	// remote returns the arguments that open path at the address a transport
	// gives for a remote host.
	remote func(address, path string) []string
}

var editors = []definition{
	{
		id:       VSCode,
		name:     "VS Code",
		download: "https://code.visualstudio.com/download",
		commands: []string{"code"},
		paths: func(home string) []string {
			switch runtime.GOOS {
			case "darwin":
				const bin = "Visual Studio Code.app/Contents/Resources/app/bin/code"
				return []string{filepath.Join("/Applications", bin), filepath.Join(home, "Applications", bin)}
			case "windows":
				return []string{filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Microsoft VS Code", "bin", "code.cmd")}
			}
			return []string{
				"/usr/share/code/bin/code",
				"/snap/bin/code",
				"/opt/visual-studio-code/bin/code",
				"/var/lib/flatpak/exports/bin/com.visualstudio.code",
				filepath.Join(home, ".local/share/flatpak/exports/bin/com.visualstudio.code"),
			}
		},
		remote: func(address, path string) []string { return []string{"--remote", address, path} },
	},
	{
		id:       Zed,
		name:     "Zed",
		download: "https://zed.dev/download",
		// Some Linux packages install the command as zeditor.
		commands: []string{"zed", "zeditor"},
		paths: func(home string) []string {
			switch runtime.GOOS {
			case "darwin":
				const bin = "Zed.app/Contents/MacOS/cli"
				return []string{filepath.Join("/Applications", bin), filepath.Join(home, "Applications", bin)}
			case "windows":
				return []string{filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Zed", "bin", "zed.exe")}
			}
			return []string{
				filepath.Join(home, ".local/bin/zed"),
				filepath.Join(home, ".local/zed.app/bin/zed"),
				"/var/lib/flatpak/exports/bin/dev.zed.Zed",
				filepath.Join(home, ".local/share/flatpak/exports/bin/dev.zed.Zed"),
			}
		},
		remote: func(address, path string) []string { return []string{address + path} },
	},
}

// List returns the supported editors and whether each is installed.
func List() []Editor {
	out := make([]Editor, 0, len(editors))
	for _, d := range editors {
		_, ok := d.find()
		out = append(out, Editor{ID: d.id, Name: d.name, Installed: ok, DownloadURL: d.download})
	}
	return out
}

// Choose returns the editor to use: the saved choice when it names a
// supported editor, otherwise the first one installed, otherwise VS Code.
func Choose(saved string) Editor {
	list := List()
	for _, e := range list {
		if e.ID == saved {
			return e
		}
	}
	for _, e := range list {
		if e.Installed {
			return e
		}
	}
	return list[0]
}

// Valid reports whether id names a supported editor.
func Valid(id string) bool {
	_, ok := lookup(id)
	return ok
}

// Open opens path, on this computer, in the editor.
func Open(ctx context.Context, id, path string) error {
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("%s does not exist", path)
	}
	return run(ctx, id, func(d definition) []string { return []string{path} })
}

// OpenRemote opens path on a remote host in the editor, at the address the
// host's transport gives for that editor.
func OpenRemote(ctx context.Context, id, address, path string) error {
	return run(ctx, id, func(d definition) []string { return d.remote(address, path) })
}

func run(ctx context.Context, id string, args func(definition) []string) error {
	d, ok := lookup(id)
	if !ok {
		return fmt.Errorf("unknown editor %q", id)
	}
	bin, ok := d.find()
	if !ok {
		return fmt.Errorf("%s isn't installed on this computer. Install it, or choose another editor in Settings", d.name)
	}
	if _, err := sysenv.Output(ctx, "", nil, bin, args(d)...); err != nil {
		return fmt.Errorf("open %s: %w", d.name, err)
	}
	return nil
}

func lookup(id string) (definition, bool) {
	for _, d := range editors {
		if d.id == id {
			return d, true
		}
	}
	return definition{}, false
}

// find returns the editor's command, from the PATH or a standard install
// location.
func (d definition) find() (string, bool) {
	for _, name := range d.commands {
		if bin, ok := sysenv.LookPath(name); ok {
			return bin, true
		}
	}
	home, _ := os.UserHomeDir()
	for _, p := range d.paths(home) {
		if bin, ok := sysenv.LookPath(p); ok {
			return bin, true
		}
	}
	return "", false
}
