package stats

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
)

// ContainerUsage measures the stack's running containers with docker stats,
// and their restart counts with docker inspect.
func ContainerUsage(ctx context.Context, project compose.Project, containers []compose.Container) ([]Container, error) {
	services := map[string]string{}
	var names []string
	for _, c := range containers {
		if c.State == "running" {
			services[c.Name] = c.Service
			names = append(names, c.Name)
		}
	}
	if len(names) == 0 {
		return []Container{}, nil
	}
	statsOut, err := project.Docker(ctx, append([]string{"stats", "--no-stream", "--format", "json"}, names...)...)
	if err != nil {
		return nil, err
	}
	inspectOut, err := project.Docker(ctx, append([]string{"inspect", "--format", `{{.Name}}{{"\t"}}{{.RestartCount}}`}, names...)...)
	if err != nil {
		return nil, err
	}
	restarts, err := parseRestarts(inspectOut)
	if err != nil {
		return nil, err
	}
	usage, err := parseStats(statsOut)
	if err != nil {
		return nil, err
	}
	for i := range usage {
		usage[i].Service = services[usage[i].Container]
		usage[i].Restarts = restarts[usage[i].Container]
	}
	return usage, nil
}

// statsLine is one container in docker stats' JSON, which has a line each.
type statsLine struct {
	Name     string `json:"Name"`
	CPUPerc  string `json:"CPUPerc"`
	MemUsage string `json:"MemUsage"`
	NetIO    string `json:"NetIO"`
}

func parseStats(out string) ([]Container, error) {
	usage := []Container{}
	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		if strings.TrimSpace(scanner.Text()) == "" {
			continue
		}
		var line statsLine
		if err := json.Unmarshal(scanner.Bytes(), &line); err != nil {
			return nil, fmt.Errorf("parse docker stats: %w", err)
		}
		c := Container{Container: line.Name}
		var err error
		if c.CPUPercent, err = strconv.ParseFloat(strings.TrimSuffix(line.CPUPerc, "%"), 64); err != nil {
			return nil, fmt.Errorf("parse docker stats: cpu %q", line.CPUPerc)
		}
		if c.MemoryBytes, c.MemoryLimitBytes, err = parsePair(line.MemUsage); err != nil {
			return nil, fmt.Errorf("parse docker stats: memory: %w", err)
		}
		if c.NetworkInBytes, c.NetworkOutBytes, err = parsePair(line.NetIO); err != nil {
			return nil, fmt.Errorf("parse docker stats: network: %w", err)
		}
		usage = append(usage, c)
	}
	return usage, scanner.Err()
}

// parseRestarts reads "<name>\t<count>" lines. docker inspect names carry a
// leading slash.
func parseRestarts(out string) (map[string]int, error) {
	restarts := map[string]int{}
	for line := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
		name, count, ok := strings.Cut(line, "\t")
		n, err := strconv.Atoi(strings.TrimSpace(count))
		if !ok || err != nil {
			return nil, fmt.Errorf("parse docker inspect: %q", line)
		}
		restarts[strings.TrimPrefix(name, "/")] = n
	}
	return restarts, nil
}

// parsePair reads "<size> / <size>", as docker stats writes memory and network.
func parsePair(s string) (uint64, uint64, error) {
	first, second, ok := strings.Cut(s, " / ")
	if !ok {
		return 0, 0, fmt.Errorf("%q is not two sizes", s)
	}
	a, err := parseSize(first)
	if err != nil {
		return 0, 0, err
	}
	b, err := parseSize(second)
	return a, b, err
}

// sizeUnits are the suffixes docker stats writes: memory in powers of 1024,
// network in powers of 1000.
var sizeUnits = map[string]float64{
	"B": 1, "kB": 1e3, "KB": 1e3, "MB": 1e6, "GB": 1e9, "TB": 1e12, "PB": 1e15,
	"KiB": 1 << 10, "MiB": 1 << 20, "GiB": 1 << 30, "TiB": 1 << 40,
}

func parseSize(s string) (uint64, error) {
	s = strings.TrimSpace(s)
	i := strings.IndexFunc(s, func(r rune) bool { return r != '.' && (r < '0' || r > '9') })
	if i < 0 {
		return 0, fmt.Errorf("size %q has no unit", s)
	}
	n, err := strconv.ParseFloat(s[:i], 64)
	unit, known := sizeUnits[s[i:]]
	if err != nil || !known {
		return 0, fmt.Errorf("size %q is not understood", s)
	}
	return uint64(n * unit), nil
}
