package main

import (
	"errors"
	"path/filepath"
	"strings"

	"tailscale.com/ipn"
	"tailscale.com/ipn/store"
	"tailscale.com/tsnet"
	"tailscale.com/types/logger"
)

func node(dataDir string, cfg settings) (*tsnet.Server, error) {
	hostname := strings.TrimSpace(cfg.Hostname)
	if hostname == "" {
		return nil, errors.New("Enter a tailnet hostname and restart Tailscale.")
	}
	state, err := store.New(logger.Discard, filepath.Join(dataDir, "tailscaled.state"))
	if err != nil {
		return nil, errors.New("Could not open Tailscale’s saved state. Check the plugin’s data folder and restart Tailscale.")
	}
	key := strings.TrimSpace(cfg.AuthKey)
	if key == "" {
		// tsnet writes a machine key before login. A cancelled join can
		// leave a state file without a profile to resume.
		profile, err := state.ReadState(ipn.CurrentProfileStateKey)
		if err != nil || len(profile) == 0 {
			return nil, errors.New("Enter an auth key in Tailscale settings and restart the plugin to join your tailnet.")
		}
	}
	return &tsnet.Server{Dir: dataDir, Store: state, Hostname: hostname, AuthKey: key}, nil
}
