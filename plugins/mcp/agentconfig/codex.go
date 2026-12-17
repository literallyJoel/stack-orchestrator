package agentconfig

import (
	"bytes"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/literallyJoel/stack-orchestrator/internal/store"
)

// The app's block for a server is marked by comments naming it.
func tomlBegin(name string) string { return "# BEGIN " + name + " (managed by Stack Orchestrator)" }
func tomlEnd(name string) string   { return "# END " + name }

func codexBlock(name string, e Entry) string {
	return fmt.Sprintf("%s\n[mcp_servers.%s]\nurl = %q\nhttp_headers = { Authorization = %q }\n%s\n",
		tomlBegin(name), name, e.URL, "Bearer "+e.Token, tomlEnd(name))
}

type codexConfig struct {
	name                 string
	before, block, after string
	unowned              bool
}

func markerLine(name string) *regexp.Regexp {
	return regexp.MustCompile("(?m)^[\t ]*(?:" + regexp.QuoteMeta(tomlBegin(name)) + "|" + regexp.QuoteMeta(tomlEnd(name)) + ")[\t ]*\r?(?:\n|$)")
}

func readCodexConfig(path, name string) (codexConfig, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- Reads the Codex config from its configured home, including configs symlinked by the user.
	if os.IsNotExist(err) {
		return codexConfig{name: name}, nil
	}
	if err != nil {
		return codexConfig{}, err
	}
	config, err := splitCodexConfig(string(data), name)
	if err != nil {
		return codexConfig{}, fmt.Errorf("%s: %w", path, err)
	}
	return config, nil
}

func splitCodexConfig(text, name string) (codexConfig, error) {
	settings, hasServer, err := otherSettings(text, name)
	if err != nil {
		return codexConfig{}, err
	}
	var markers [][]int
	for _, pos := range markerLine(name).FindAllStringIndex(text, -1) {
		// TOML allows marker-shaped lines inside multiline strings. An invalid
		// token in place of a comment fails to parse; inside a string it is text.
		var probe map[string]any
		if _, err := toml.Decode(text[:pos[0]]+"@\n"+text[pos[1]:], &probe); err != nil {
			markers = append(markers, pos)
		}
	}
	if len(markers) == 0 {
		return codexConfig{name: name, before: text, unowned: hasServer}, nil
	}
	if len(markers) != 2 || strings.TrimSpace(text[markers[0][0]:markers[0][1]]) != tomlBegin(name) ||
		strings.TrimSpace(text[markers[1][0]:markers[1][1]]) != tomlEnd(name) {
		return codexConfig{}, fmt.Errorf("unpaired or repeated MCP config markers")
	}
	start, end := markers[0][0], markers[1][1]
	cfg := codexConfig{name: name, before: text[:start], block: text[start:end], after: text[end:]}
	outside, stillRegistered, err := otherSettings(cfg.before+cfg.after, name)
	if err != nil || !hasServer || stillRegistered || settings != outside {
		return codexConfig{}, fmt.Errorf("MCP markers must enclose only the %q server definition", name)
	}
	return cfg, nil
}

// Removing the block must preserve the meaning of every unrelated TOML value.
// Compare decoded settings while retaining the original document for writing.
func otherSettings(text, name string) (string, bool, error) {
	var doc map[string]any
	if _, err := toml.Decode(text, &doc); err != nil {
		return "", false, fmt.Errorf("invalid TOML: %w", err)
	}
	servers, ok := doc["mcp_servers"].(map[string]any)
	if !ok && doc["mcp_servers"] != nil {
		return "", false, fmt.Errorf("mcp_servers must be a TOML table")
	}
	_, registered := servers[name]
	delete(servers, name)
	if len(servers) == 0 {
		delete(doc, "mcp_servers")
	}
	var canonical bytes.Buffer
	err := toml.NewEncoder(&canonical).Encode(doc)
	return canonical.String(), registered, err
}

func (cfg codexConfig) write(path string, entry *Entry) (bool, error) {
	if entry == nil && cfg.block == "" {
		return false, nil
	}
	text := cfg.before
	if entry != nil {
		if cfg.unowned {
			return false, fmt.Errorf("%s: MCP server %q is configured outside the managed block", path, cfg.name)
		}
		// BurntSushi accepts extending an inline table via a later table header.
		// Declaring our key first also detects a sealed mcp_servers assignment.
		var probe map[string]any
		if _, err := toml.Decode("mcp_servers."+cfg.name+" = {}\n"+strings.TrimPrefix(cfg.before+cfg.after, "\uFEFF"), &probe); err != nil {
			return false, fmt.Errorf("%s: cannot extend mcp_servers: %w", path, err)
		}
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		text += codexBlock(cfg.name, *entry)
	}
	text += cfg.after
	if _, _, err := otherSettings(text, cfg.name); err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	return true, store.WriteFile(path, []byte(text), 0o600)
}
