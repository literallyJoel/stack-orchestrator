package compose

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
)

type Variable struct {
	Name string `json:"name"`
	// HasDefault is true when a reference gives a default (${NAME:-x} or
	// ${NAME-x}), so the variable needs no value.
	HasDefault bool `json:"hasDefault"`
	// Files are the compose files that reference it, by file name.
	Files     []string `json:"files"`
	InEnvFile bool     `json:"inEnvFile"`
}

var reference = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)([^}]*)\}|\$([A-Za-z_][A-Za-z0-9_]*)`)

// Variables lists the variables a stack's compose files reference, by name.
// Only names are read from the env file, never values. Files that cannot be
// read are left out.
func Variables(st Project) []Variable {
	found := map[string]*Variable{}
	for _, f := range st.Files {
		b, err := os.ReadFile(f) // #nosec G304 -- Compose files are explicitly selected in the stack settings and may live outside the workspace.
		if err != nil {
			continue
		}
		for _, m := range reference.FindAllStringSubmatch(string(b), -1) {
			name := m[1]
			if name == "" {
				name = m[3]
			}
			v := found[name]
			if v == nil {
				v = &Variable{Name: name}
				found[name] = v
			}
			v.HasDefault = v.HasDefault || strings.HasPrefix(m[2], ":-") || strings.HasPrefix(m[2], "-")
			if !slices.Contains(v.Files, filepath.Base(f)) {
				v.Files = append(v.Files, filepath.Base(f))
			}
		}
	}
	set := envFileNames(EnvFile(st))
	out := make([]Variable, 0, len(found))
	for _, v := range found {
		v.InEnvFile = set[v.Name]
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func envFileNames(path string) map[string]bool {
	names := map[string]bool{}
	b, err := os.ReadFile(path) // #nosec G304 -- The env file belongs to the selected Compose project; only variable names are returned.
	if path == "" || err != nil {
		return names
	}
	for _, line := range strings.Split(string(b), "\n") {
		if k, _, ok := strings.Cut(strings.TrimSpace(line), "="); ok && !strings.HasPrefix(k, "#") {
			names[strings.TrimSpace(k)] = true
		}
	}
	return names
}
