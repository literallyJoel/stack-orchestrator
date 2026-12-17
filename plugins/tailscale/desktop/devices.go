package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/sysenv"
	"tailscale.com/net/tsaddr"
)

type device struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Online  bool   `json:"online"`
	Address string `json:"address"`
}

func cli() (string, error) {
	if path, ok := sysenv.LookPath("tailscale"); ok {
		return path, nil
	}
	return "", errors.New("install the Tailscale CLI on this computer and sign in to your tailnet")
}

// The Tailscale client supplies both the device list and the host keys used
// by tailscale ssh. Only expose the fields needed by the device picker.
func devices(ctx context.Context) ([]device, error) {
	bin, err := cli()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeoutCause(ctx, 10*time.Second, errors.New("Tailscale took too long to list your devices"))
	defer cancel()
	data, err := sysenv.Command(ctx, "", nil, bin, "status", "--json").Output()
	if err != nil {
		if cause := context.Cause(ctx); cause != nil {
			return nil, cause
		}
		return nil, errors.New("open Tailscale on this computer and check that it is connected")
	}
	var status struct {
		BackendState string
		Peer         map[string]struct {
			ID, DNSName, HostName string
			Online, Expired       bool
			SSHHostKeys           []string `json:"sshHostKeys"`
			TailscaleIPs          []netip.Addr
		}
	}
	if err := json.Unmarshal(data, &status); err != nil {
		return nil, errors.New("could not read the device list from Tailscale")
	}
	if status.BackendState != "Running" {
		return nil, errors.New("connect this computer to Tailscale to see your devices")
	}
	out := []device{}
	for _, peer := range status.Peer {
		if peer.ID == "" || peer.Expired || len(peer.SSHHostKeys) == 0 {
			continue
		}
		for _, ip := range peer.TailscaleIPs {
			if tsaddr.IsTailscaleIP(ip) {
				name := cmp.Or(strings.TrimSuffix(peer.DNSName, "."), peer.HostName, ip.String())
				out = append(out, device{peer.ID, name, peer.Online, ip.String()})
				break
			}
		}
	}
	slices.SortFunc(out, func(a, b device) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}
