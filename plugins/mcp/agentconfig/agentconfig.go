// Package agentconfig writes the Stack Orchestrator MCP server into the config
// files agents read, and removes it again. Other settings in those files are
// kept as they are.
package agentconfig

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/literallyJoel/stack-orchestrator/internal/agentcli"
	"github.com/literallyJoel/stack-orchestrator/internal/store"
)

const ServerName = "stack-orchestrator"

type Entry struct {
	URL   string
	Token string
}

// Change describes one file an apply or remove touches. Snippet never contains
// the token.
type Change struct {
	Target  string `json:"target"`
	Path    string `json:"path"`
	Action  string `json:"action"`
	Snippet string `json:"snippet"`
}

type format struct {
	file string
	// Keys lead to the JSON object holding the servers. Empty means the
	// app owns a marked block in a TOML file.
	keys       []string
	serverType string
	name       string
}

var formats = map[string]format{
	"claude":   {file: ".claude.json", keys: []string{"mcpServers"}, serverType: "http"},
	"codex":    {file: "config.toml"},
	"opencode": {file: filepath.Join("opencode", "opencode.json"), keys: []string{"mcp", "servers"}, serverType: "remote"},
}

// A Registration binds the format to the same path and label for previews,
// writes, and removal. Relays use a separate server name in the same file.
type Registration struct {
	Name   string
	Path   string
	format format
}

type Agent struct {
	ID  string
	Own Registration
	cli agentcli.Agent
}

func Agents(name string) []Agent {
	agents := make([]Agent, 0, len(agentcli.Agents))
	for _, cli := range agentcli.Agents {
		f, ok := formats[cli.ID]
		if !ok {
			continue
		}
		f.name = name
		agents = append(agents, Agent{ID: cli.ID, cli: cli, Own: f.registration(cli.ConfigDir(), cli.Name)})
	}
	return agents
}

func Validate(ids []string) error {
	for _, id := range ids {
		_, supported := formats[id]
		if _, ok := agentcli.Lookup(id); !ok || !supported {
			return fmt.Errorf("there is no agent called %s", id)
		}
	}
	return nil
}

func (a Agent) Managed(appDir string) Registration {
	return a.Own.format.registration(a.cli.ManagedConfigDir(appDir), a.Own.Name+" (run by Stack Orchestrator)")
}

func (f format) registration(dir, name string) Registration {
	return Registration{Name: name, Path: filepath.Join(dir, f.file), format: f}
}

func (r Registration) Preview(e Entry) Change {
	return Change{Target: r.Name, Path: r.Path, Action: "add", Snippet: r.format.snippet(e)}
}

func (r Registration) Apply(e Entry) (Change, error) {
	if _, err := r.format.update(r.Path, &e); err != nil {
		return Change{}, err
	}
	return r.Preview(e), nil
}

func (r Registration) Remove() (Change, error) {
	changed, err := r.format.update(r.Path, nil)
	if err != nil {
		return Change{}, err
	}
	action := "none"
	if changed {
		action = "remove"
	}
	return Change{Target: r.Name, Path: r.Path, Action: action}, nil
}

// A nil entry removes just the app's registration, leaving an absent file alone.
func (f format) update(path string, entry *Entry) (bool, error) {
	// A local daemon and desktop relay can edit different entries in the same
	// file. Lock its directory because atomic replacement changes its inode.
	dir := filepath.Dir(path)
	if entry != nil {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return false, err
		}
	}
	parent, err := os.Open(dir) // #nosec G304 -- Locks the directory of the selected agent config so atomic file replacement does not invalidate the lock.
	if entry == nil && os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer func() { _ = parent.Close() }()
	if err := syscall.Flock(int(parent.Fd()), syscall.LOCK_EX); err != nil {
		return false, err
	}
	if f.keys == nil {
		cfg, err := readCodexConfig(path, f.name)
		if err != nil {
			return false, err
		}
		return cfg.write(path, entry)
	}
	doc, err := readJSONObject(path)
	if err != nil {
		return false, err
	}
	servers, err := f.servers(doc, entry != nil)
	if err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	if entry != nil {
		servers[f.name] = f.server(*entry)
	} else {
		if _, ok := servers[f.name]; !ok {
			return false, nil
		}
		delete(servers, f.name)
	}
	return true, store.WriteJSONFile(path, doc, 0o600)
}

type State string

const (
	Missing State = "missing"
	// Current means it lists the server exactly as Apply would write it.
	Current State = "current"
	// Stale means it lists the server differently, such as with an old token,
	// so agents reading it cannot connect.
	Stale State = "stale"
)

func (r Registration) State(e Entry) (State, error) {
	f, path := r.format, r.Path
	if f.keys == nil {
		cfg, err := readCodexConfig(path, f.name)
		switch {
		case err != nil:
			return "", err
		case cfg.unowned:
			return Stale, nil
		case cfg.block == "":
			return Missing, nil
		case strings.TrimSpace(cfg.block) == strings.TrimSpace(codexBlock(f.name, e)):
			return Current, nil
		}
		return Stale, nil
	}
	doc, err := readJSONObject(path)
	if err != nil {
		return "", err
	}
	servers, err := f.servers(doc, false)
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	saved, ok := servers[f.name]
	if !ok {
		return Missing, nil
	}
	a, _ := json.Marshal(saved)
	b, _ := json.Marshal(f.server(e))
	if bytes.Equal(a, b) {
		return Current, nil
	}
	return Stale, nil
}

func (f format) snippet(e Entry) string {
	e.Token = "<token>"
	if f.keys == nil {
		return codexBlock(f.name, e)
	}
	doc := map[string]any{f.name: f.server(e)}
	for i := len(f.keys) - 1; i >= 0; i-- {
		doc = map[string]any{f.keys[i]: doc}
	}
	b, _ := json.MarshalIndent(doc, "", "  ")
	return string(b)
}

func (f format) server(e Entry) map[string]any {
	return map[string]any{
		"type":    f.serverType,
		"url":     e.URL,
		"headers": map[string]string{"Authorization": "Bearer " + e.Token},
	}
}

func (f format) servers(doc map[string]any, create bool) (map[string]any, error) {
	obj := doc
	for i, k := range f.keys {
		child, found := obj[k]
		if !found {
			if !create {
				return nil, nil
			}
			next := map[string]any{}
			obj[k] = next
			obj = next
			continue
		}
		next, ok := child.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s must be a JSON object", strings.Join(f.keys[:i+1], "."))
		}
		obj = next
	}
	return obj, nil
}

func readJSONObject(path string) (map[string]any, error) {
	b, err := os.ReadFile(path) // #nosec G304 -- Reads the agent config from its configured home, including configs symlinked by the user.
	if os.IsNotExist(err) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return map[string]any{}, nil
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("%s is not valid JSON, so it was left alone: %w", path, err)
	}
	if err := dec.Decode(new(json.RawMessage)); err != io.EOF {
		return nil, fmt.Errorf("%s contains data after its JSON object, so it was left alone", path)
	}
	if doc == nil {
		return nil, fmt.Errorf("%s must contain a JSON object", path)
	}
	return doc, nil
}
