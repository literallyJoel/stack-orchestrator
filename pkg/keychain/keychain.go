// Package keychain stores small secrets in the system's secret store: the login
// Keychain on macOS, and the Secret Service (GNOME Keyring, KWallet) elsewhere.
package keychain

import "errors"

var ErrNotFound = errors.New("not found in the secret store")

func LoadOrCreate(service, account string, create func() string) (string, error) {
	value, err := Load(service, account)
	if err == nil && value != "" {
		return value, nil
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		return "", err
	}
	value = create()
	if err := Save(service, account, value); err != nil {
		return "", err
	}
	return value, nil
}
