package keychain

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// exitItemNotFound is what `security` returns for a missing item.
const exitItemNotFound = 44

// Save stores value for service and account. The value is sent to `security -i`
// on stdin, as hex, so it never appears in process arguments.
func Save(service, account, value string) error {
	cmd := exec.Command("security", "-i")
	cmd.Stdin = strings.NewReader(fmt.Sprintf("add-generic-password -U -s %q -a %q -X %s\n",
		service, account, hex.EncodeToString([]byte(value))))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("save to Keychain: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// Load returns the stored value, or ErrNotFound.
func Load(service, account string) (string, error) {
	// -w prints non-ASCII secrets as unmarked hex, indistinguishable from a
	// literal token. -g marks hex with 0x and writes the password to stderr.
	cmd := exec.Command("security", "find-generic-password", "-s", service, "-a", account, "-g")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == exitItemNotFound {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("read from Keychain: %w", err)
	}
	value, ok := strings.CutPrefix(strings.TrimSuffix(stderr.String(), "\n"), "password: ")
	if ok {
		switch {
		case value == "":
			return "", nil
		case len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"':
			return value[1 : len(value)-1], nil
		case strings.HasPrefix(value, "0x"):
			// A quoted rendering can follow the bytes.
			raw, _, _ := strings.Cut(value[2:], " ")
			if data, err := hex.DecodeString(raw); err == nil {
				return string(data), nil
			}
		}
	}
	return "", errors.New("read from Keychain: unexpected password format")
}

// Delete removes the item. A missing item is not an error.
func Delete(service, account string) error {
	err := exec.Command("security", "delete-generic-password", "-s", service, "-a", account).Run()
	if err == nil {
		return nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == exitItemNotFound {
		return nil
	}
	return fmt.Errorf("remove from Keychain: %w", err)
}
