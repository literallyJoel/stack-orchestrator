package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/store"
)

const (
	systemdUnit   = "stack-orchestrator.service"
	launchdLabel  = "com.local.stack-orchestrator.server"
	launchdPlistF = launchdLabel + ".plist"
)

// installService runs the server at login: as a systemd user service on
// Linux, or a launchd agent on macOS.
func installService(exe, appDir string) (string, error) {
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	switch runtime.GOOS {
	case "linux":
		return installSystemd(exe, appDir)
	case "darwin":
		return installLaunchd(exe, appDir)
	}
	return "", fmt.Errorf("installing a service is not supported on %s. Run %q from your own startup instead", runtime.GOOS, exe+" serve")
}

func uninstallService() (string, error) {
	switch runtime.GOOS {
	case "linux":
		path, err := systemdUnitPath()
		if err != nil {
			return "", err
		}
		_ = exec.Command("systemctl", "--user", "disable", "--now", systemdUnit).Run()
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		_ = exec.Command("systemctl", "--user", "daemon-reload").Run()
		return "Removed " + path, nil
	case "darwin":
		path, err := launchdPlistPath()
		if err != nil {
			return "", err
		}
		_ = exec.Command("launchctl", "bootout", "gui/"+strconv.Itoa(os.Getuid())+"/"+launchdLabel).Run() // #nosec G204 -- The service target consists of the current numeric UID and a fixed label.
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		return "Removed " + path, nil
	}
	return "", fmt.Errorf("services are not supported on %s", runtime.GOOS)
}

func systemdUnitPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "systemd", "user", systemdUnit), nil
}

// systemdQuote quotes a value for an Exec or Environment line.
func systemdQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%", "$", "$$").Replace(s) + `"`
}

// stopForService waits for a detached server to release the socket before
// the service manager starts its copy. Running jobs can refuse the handover.
func stopForService(appDir string) error {
	err := callLocal(appDir, "ServerService.Stop", nil, false)
	if err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, syscall.ECONNREFUSED) {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return WaitStopped(ctx, appDir)
}

func installSystemd(exe, appDir string) (string, error) {
	path, err := systemdUnitPath()
	if err != nil {
		return "", err
	}
	if err := stopForService(appDir); err != nil {
		return "", err
	}
	unit := fmt.Sprintf(`[Unit]
Description=Stack Orchestrator server
After=network-online.target

[Service]
Type=simple
ExecStart=%s serve
Environment=%s
Restart=on-failure
RestartSec=5

[Install]
WantedBy=default.target
`, systemdQuote(exe), systemdQuote("STACK_ORCHESTRATOR_DIR="+appDir))
	if err := store.WriteFile(path, []byte(unit), 0o600); err != nil {
		return "", err
	}
	if out, err := exec.Command("systemctl", "--user", "daemon-reload").CombinedOutput(); err != nil {
		return "", fmt.Errorf("systemctl --user daemon-reload: %w: %s", err, strings.TrimSpace(string(out)))
	}
	if out, err := exec.Command("systemctl", "--user", "enable", "--now", systemdUnit).CombinedOutput(); err != nil {
		return "", fmt.Errorf("systemctl --user enable: %w: %s", err, strings.TrimSpace(string(out)))
	}
	msg := "Installed " + path + " and started it."
	if user := os.Getenv("USER"); user != "" {
		msg += "\nTo keep it running while you are logged out, run: sudo loginctl enable-linger " + user
	}
	return msg, nil
}

func launchdPlistPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "LaunchAgents", launchdPlistF), nil
}

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

func installLaunchd(exe, appDir string) (string, error) {
	path, err := launchdPlistPath()
	if err != nil {
		return "", err
	}
	if err := stopForService(appDir); err != nil {
		return "", err
	}
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
		<string>serve</string>
	</array>
	<key>EnvironmentVariables</key>
	<dict>
		<key>STACK_ORCHESTRATOR_DIR</key>
		<string>%s</string>
	</dict>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<dict>
		<key>SuccessfulExit</key>
		<false/>
	</dict>
	<key>StandardOutPath</key>
	<string>%s</string>
	<key>StandardErrorPath</key>
	<string>%s</string>
</dict>
</plist>
`, launchdLabel, xmlEscape(exe), xmlEscape(appDir), xmlEscape(logPath(appDir)), xmlEscape(logPath(appDir)))
	if err := store.WriteFile(path, []byte(plist), 0o600); err != nil {
		return "", err
	}
	domain := "gui/" + strconv.Itoa(os.Getuid())
	_ = exec.Command("launchctl", "bootout", domain+"/"+launchdLabel).Run()                            // #nosec G204 -- The service target consists of the current numeric UID and a fixed label.
	if out, err := exec.Command("launchctl", "bootstrap", domain, path).CombinedOutput(); err != nil { // #nosec G204 -- Launchd uses the current numeric UID and the app-generated plist in the user config directory.
		return "", fmt.Errorf("launchctl bootstrap: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return "Installed " + path + " and started it.", nil
}
