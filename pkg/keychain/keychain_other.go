//go:build !darwin

package keychain

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Secrets go to the Secret Service through libsecret's `secret-tool`, which
// GNOME Keyring and KWallet both provide. Where there is no Secret Service, such
// as a minimal desktop or a session without a keyring daemon, they are kept in a
// file only the user can read instead, as git and docker credential stores do.

// secretToolTimeout leaves time for the keyring's unlock prompt.
const secretToolTimeout = 2 * time.Minute

// errUnavailable means the Secret Service could not be used.
var errUnavailable = errors.New("secret service unavailable")

var warnFallback sync.Once

// Save stores value for service and account. The value is sent on stdin, so it
// never appears in process arguments.
func Save(service, account, value string) error {
	_, err := secretTool(strings.NewReader(value), "store", "--label", service, "service", service, "account", account)
	if err == nil {
		if err := os.Remove(filePath(service, account)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Printf("Remove fallback secret file: %v", err)
		}
		return nil
	}
	warnFallback.Do(func() {
		log.Printf("Secret Service unavailable (%v). Storing secrets in %s instead.", err, fileDir())
	})
	return saveFile(service, account, value)
}

// Load returns the stored value, or ErrNotFound.
func Load(service, account string) (string, error) {
	out, err := secretTool(nil, "lookup", "service", service, "account", account)
	if err == nil {
		return strings.TrimRight(out, "\n"), nil
	}
	if !errors.Is(err, ErrNotFound) && !errors.Is(err, errUnavailable) {
		return "", err
	}
	return loadFile(service, account)
}

// Delete removes the item. A missing item is not an error.
func Delete(service, account string) error {
	_, err := secretTool(nil, "clear", "service", service, "account", account)
	if err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, errUnavailable) {
		return err
	}
	if err := os.Remove(filePath(service, account)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove secret: %w", err)
	}
	return nil
}

// secretTool runs secret-tool. A run that fails without printing an error is
// how it reports a missing item; one that cannot start or reach the Secret
// Service is errUnavailable.
func secretTool(stdin *strings.Reader, args ...string) (string, error) {
	bin, err := exec.LookPath("secret-tool")
	if err != nil {
		return "", fmt.Errorf("%w: secret-tool is not installed", errUnavailable)
	}
	ctx, cancel := context.WithTimeout(context.Background(), secretToolTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...) // #nosec G204 -- Calls the resolved secret-tool executable with discrete keyring arguments. Secret values go through stdin.
	if stdin != nil {
		cmd.Stdin = stdin
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		reason := strings.TrimSpace(stderr.String())
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && reason == "" {
			return "", ErrNotFound
		}
		if reason == "" {
			reason = err.Error()
		}
		return "", fmt.Errorf("%w: %s", errUnavailable, reason)
	}
	return stdout.String(), nil
}

func fileDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "StackOrchestrator", "secrets")
}

func filePath(service, account string) string {
	return filepath.Join(fileDir(), fileName(service)+"."+fileName(account))
}

// fileName keeps letters, digits and dashes, so names cannot leave the folder.
func fileName(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			return r
		case r >= 'A' && r <= 'Z':
			return r + ('a' - 'A')
		default:
			return '-'
		}
	}, s)
}

func saveFile(service, account, value string) error {
	dir := fileDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("save secret: %w", err)
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("save secret: %w", err)
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString(value); err != nil {
		return fmt.Errorf("save secret: %w", errors.Join(err, f.Close()))
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("save secret: %w", err)
	}
	if err := os.Rename(f.Name(), filePath(service, account)); err != nil {
		return fmt.Errorf("save secret: %w", err)
	}
	return nil
}

func loadFile(service, account string) (string, error) {
	b, err := os.ReadFile(filePath(service, account))
	if errors.Is(err, fs.ErrNotExist) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("read secret: %w", err)
	}
	return string(b), nil
}
