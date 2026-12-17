package stats

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/sysenv"
)

// Docker runs the docker CLI with args and returns what it printed. The
// monitor asks docker about containers by their Compose labels, so it needs no
// Compose files: nothing here runs a stack's hook or reads its secrets.
type Docker func(ctx context.Context, args ...string) (string, error)

// DockerCLI is the real docker CLI. A failure reads "docker <command>:
// <reason>", without the arguments.
func DockerCLI(ctx context.Context, args ...string) (string, error) {
	out, err := sysenv.Output(ctx, "", nil, "docker", args...)
	var failed *sysenv.Error
	if errors.As(err, &failed) {
		return "", fmt.Errorf("docker %s: %s", args[0], failed.Reason)
	}
	return out, err
}

// Listed is a container of a Compose project, as docker ps lists it.
type Listed struct {
	Project   string
	Service   string
	Container string
	// State is docker's: running, exited, restarting, paused, created, dead.
	State string
	// Health is healthy, unhealthy, starting or none, read from the status text.
	Health string
	// Ports is docker's published ports text, such as "0.0.0.0:8080->80/tcp".
	Ports string
}

const (
	projectLabel = "com.docker.compose.project"
	serviceLabel = "com.docker.compose.service"
)

// List lists the containers of every Compose project, whatever their state, in
// one docker call.
func List(ctx context.Context, docker Docker) ([]Listed, error) {
	format := `{{.Label "` + projectLabel + `"}}{{"\t"}}{{.Label "` + serviceLabel + `"}}{{"\t"}}{{.Names}}{{"\t"}}{{.State}}{{"\t"}}{{.Status}}{{"\t"}}{{.Ports}}`
	out, err := docker(ctx, "ps", "--all", "--filter", "label="+projectLabel, "--format", format)
	if err != nil {
		return nil, err
	}
	return parseListed(out), nil
}

func parseListed(out string) []Listed {
	listed := []Listed{}
	for line := range strings.Lines(out) {
		fields := strings.Split(strings.TrimRight(line, "\r\n"), "\t")
		if len(fields) < 5 || fields[2] == "" {
			continue
		}
		l := Listed{Project: fields[0], Service: fields[1], Container: fields[2], State: fields[3], Health: healthFromStatus(fields[4])}
		if len(fields) > 5 {
			l.Ports = fields[5]
		}
		listed = append(listed, l)
	}
	return listed
}

// healthFromStatus reads the health check's state out of docker ps' status
// text, such as "Up 2 hours (unhealthy)" or "Up 5 seconds (health: starting)".
func healthFromStatus(status string) string {
	switch {
	case strings.Contains(status, "(unhealthy)"):
		return HealthUnhealthy
	case strings.Contains(status, "(healthy)"):
		return HealthHealthy
	case strings.Contains(status, "(health: starting)"):
		return HealthStarting
	}
	return HealthNone
}

// Health states of a container's health check.
const (
	HealthHealthy   = "healthy"
	HealthUnhealthy = "unhealthy"
	HealthStarting  = "starting"
	HealthNone      = "none"
)

// ContainerState is how one container of the stack is doing, from docker
// inspect. Only the fields below are read: a container's environment and
// command are never asked for.
type ContainerState struct {
	Service   string `json:"service"`
	Container string `json:"container"`
	// State is running, exited, restarting, paused, created, dead or removing.
	State string `json:"state"`
	// Health is none unless a running container has a health check.
	Health string `json:"health"`
	// StartedAt is when the container last started, so its uptime is the time
	// since, while it runs. It is left out for a container that never started.
	StartedAt *time.Time `json:"startedAt,omitempty"`
	// FinishedAt is when it last stopped, and is left out while it runs.
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	// ExitCode is the last exit's, or 0 for a container that has not exited.
	ExitCode int `json:"exitCode"`
	// OOMKilled is whether the kernel killed the container's last run for using
	// too much memory.
	OOMKilled bool `json:"oomKilled"`
	// Restarts is how often docker restarted it by its restart policy.
	Restarts int `json:"restarts"`
	// LastRestartAt is when the latest of those restarts happened, which is
	// StartedAt. It is left out when there has been none.
	LastRestartAt *time.Time `json:"lastRestartAt,omitempty"`
}

// inspectFormat prints one tab-separated line of exactly the fields
// ContainerState has.
const inspectFormat = `{{.Name}}{{"\t"}}{{.RestartCount}}{{"\t"}}{{.State.Status}}{{"\t"}}` +
	`{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}{{"\t"}}` +
	`{{.State.StartedAt}}{{"\t"}}{{.State.FinishedAt}}{{"\t"}}{{.State.ExitCode}}{{"\t"}}{{.State.OOMKilled}}`

// Measure measures the containers of one project: how each is doing (all of
// them, running or not), and the usage of those that run. It makes one inspect
// call, and one stats call when something runs.
func Measure(ctx context.Context, docker Docker, containers []Listed) ([]Container, []ContainerState, error) {
	if len(containers) == 0 {
		return []Container{}, []ContainerState{}, nil
	}
	names := make([]string, 0, len(containers))
	var running []string
	byName := map[string]Listed{}
	for _, c := range containers {
		names = append(names, c.Container)
		byName[c.Container] = c
		if c.State == "running" {
			running = append(running, c.Container)
		}
	}
	out, err := docker(ctx, append([]string{"inspect", "--format", inspectFormat}, names...)...)
	if err != nil {
		return nil, nil, err
	}
	states, err := parseStates(out, byName)
	if err != nil {
		return nil, nil, err
	}
	usage := []Container{}
	if len(running) > 0 {
		statsOut, err := docker(ctx, append([]string{"stats", "--no-stream", "--format", "json"}, running...)...)
		if err != nil {
			return nil, nil, err
		}
		if usage, err = parseStats(statsOut); err != nil {
			return nil, nil, err
		}
	}
	restarts := map[string]int{}
	for _, s := range states {
		restarts[s.Container] = s.Restarts
	}
	for i := range usage {
		usage[i].Service = byName[usage[i].Container].Service
		usage[i].Restarts = restarts[usage[i].Container]
	}
	return usage, states, nil
}

func parseStates(out string, byName map[string]Listed) ([]ContainerState, error) {
	states := []ContainerState{}
	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 8 {
			return nil, fmt.Errorf("parse docker inspect: %q", line)
		}
		name := strings.TrimPrefix(f[0], "/")
		restarts, err1 := strconv.Atoi(f[1])
		exit, err2 := strconv.Atoi(f[6])
		if err := errors.Join(err1, err2); err != nil {
			return nil, fmt.Errorf("parse docker inspect: %q", line)
		}
		s := ContainerState{
			Service: byName[name].Service, Container: name, State: f[2], Health: f[3],
			StartedAt: parseDockerTime(f[4]), FinishedAt: parseDockerTime(f[5]),
			ExitCode: exit, OOMKilled: f[7] == "true", Restarts: restarts,
		}
		// A container that is running has not finished: docker keeps the last
		// finish time, which is older than the start.
		if s.State == "running" || s.State == "paused" {
			s.FinishedAt = nil
		}
		// Docker can report a stale or failed probe after the process exits.
		if s.State != "running" {
			s.Health = HealthNone
		}
		if restarts > 0 {
			s.LastRestartAt = s.StartedAt
		}
		states = append(states, s)
	}
	return states, scanner.Err()
}

// parseDockerTime reads docker's timestamps, which are the zero time, year 1,
// for an event that has not happened.
func parseDockerTime(s string) *time.Time {
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(s))
	if err != nil || t.Year() <= 1 {
		return nil
	}
	return &t
}
