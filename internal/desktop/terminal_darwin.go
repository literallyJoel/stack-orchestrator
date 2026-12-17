package desktop

import (
	"fmt"
	"os/exec"
	"strings"
)

// openTerminal runs a shell command line in a new Terminal window.
func openTerminal(command string) error {
	script := fmt.Sprintf("tell application \"Terminal\"\n\tactivate\n\tdo script \"%s\"\nend tell", appleScriptEscape(command))
	return exec.Command("osascript", "-e", script).Run()
}

func appleScriptEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}
