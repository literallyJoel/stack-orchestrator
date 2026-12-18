// Package compose runs Docker Compose for a project. It uses the
// docker CLI directly, so the compose files are interpreted exactly as Compose
// would interpret them.
package compose

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/sysenv"
)

// Project is what compose runs: a project name, its files and profiles, and
// the environment it reads.
type Project struct {
	Name     string
	Files    []string
	Profiles []string
	// EnvFile, when set, is passed as --env-file instead of the .env beside the
	// first file.
	EnvFile string
	// Env holds KEY=VALUE pairs added to every compose command.
	Env            []string
	Hook           *Hook
	secretCommands map[string][]string
	secrets        []string
}

type Container struct {
	Name    string `json:"name"`
	Service string `json:"service"`
	State   string `json:"state"`
	Status  string `json:"status"`
	// Overlay is the active overlay that runs this container, when it is one
	// the overlay recreated. Empty otherwise.
	Overlay string `json:"overlay,omitempty"`
}

func baseArgs(st Project) []string {
	args := []string{"compose"}
	if st.Name != "" {
		args = append(args, "-p", st.Name)
	}
	if st.EnvFile != "" {
		args = append(args, "--env-file", st.EnvFile)
	}
	for _, f := range st.Files {
		args = append(args, "-f", f)
	}
	for _, p := range st.Profiles {
		args = append(args, "--profile", p)
	}
	return args
}

// workDir is the directory of the first compose file, so relative paths in
// the files resolve as they would for `docker compose` run there.
func workDir(st Project) string {
	return filepath.Dir(st.Files[0])
}

func Command(st Project, args ...string) jobs.Func {
	return st.dockerJob(append(baseArgs(st), args...)...)
}

func (st Project) dockerJob(args ...string) jobs.Func {
	return func(ctx context.Context, log func(string)) error {
		if len(st.Files) == 0 {
			return errors.New("the stack has no compose files")
		}
		return jobs.Command(workDir(st), st.Env, "docker", args...)(ctx, func(line string) { log(st.Redact(line)) })
	}
}

// EnvFile is the env file compose reads for a stack: the one set on it, or else
// the .env beside its first compose file. It is "" when there is none.
func EnvFile(st Project) string {
	if st.EnvFile != "" || len(st.Files) == 0 {
		return st.EnvFile
	}
	path := filepath.Join(workDir(st), ".env")
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return path
}

func commandWithSecrets(st Project, args ...string) jobs.Func {
	return func(ctx context.Context, log func(string)) error {
		project, err := WithSecrets(ctx, st)
		if err != nil {
			return err
		}
		return Command(project, args...)(ctx, log)
	}
}

// Up starts the stack in the background.
func Up(st Project) jobs.Func { return commandWithSecrets(st, "up", "-d", "--remove-orphans") }

// Down also stops services whose profiles were deselected since the last start.
func Down(st Project) jobs.Func {
	st.Profiles = []string{"*"}
	return Command(st, "down")
}

func Build(st Project) jobs.Func { return commandWithSecrets(st, "build") }

func Restart(st Project, service string) jobs.Func {
	return Command(st, "restart", service)
}

func Logs(st Project, service string, follow bool) jobs.Func {
	args := []string{"logs", "--tail", "300"}
	if follow {
		args = append(args, "--follow")
	}
	return Command(st, append(args, "--", service)...)
}

type Service struct {
	Name    string `json:"name"`
	Image   string `json:"image"`
	Context string `json:"context"`
	// WorkingDir is the directory the service's process starts in, inside the
	// container.
	WorkingDir string  `json:"workingDir,omitempty"`
	Mounts     []Mount `json:"mounts,omitempty"`
	// Healthcheck is whether the service defines a health check that is on.
	Healthcheck bool              `json:"healthcheck,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
	// Ports are the container ports the service publishes on the host.
	Ports []Port `json:"ports,omitempty"`
}

// Port is a container port a service publishes on the host.
type Port struct {
	// HostIP is the address it is bound to on the host, or "" for all.
	HostIP    string `json:"hostIp,omitempty"`
	Published int    `json:"published"`
	Target    int    `json:"target"`
	// Protocol is tcp or udp.
	Protocol string `json:"protocol"`
}

type Mount struct {
	Source string `json:"source"`
	Target string `json:"target"`
}

// Services lists the stack's services. It also serves as validation: a
// broken compose file fails here.
func Services(ctx context.Context, st Project) ([]Service, error) {
	out, err := Resolved(ctx, st)
	if err != nil {
		return nil, err
	}
	return ParseServices(out)
}

// ParseServices reads services from `compose config --format json`, sorted by
// name. Context is set only for services built from source.
func ParseServices(out []byte) ([]Service, error) {
	var parsed struct {
		Services map[string]struct {
			Image      string `json:"image"`
			WorkingDir string `json:"working_dir"`
			Build      *struct {
				Context string `json:"context"`
			} `json:"build"`
			Healthcheck *struct {
				Test    []string `json:"test"`
				Disable bool     `json:"disable"`
			} `json:"healthcheck"`
			Labels map[string]string `json:"labels"`
			Ports  []struct {
				HostIP    string `json:"host_ip"`
				Target    int    `json:"target"`
				Published string `json:"published"`
				Protocol  string `json:"protocol"`
			} `json:"ports"`
			Volumes []struct {
				Type   string `json:"type"`
				Source string `json:"source"`
				Target string `json:"target"`
			} `json:"volumes"`
		} `json:"services"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return nil, fmt.Errorf("parse compose config: %w", err)
	}
	services := make([]Service, 0, len(parsed.Services))
	for name, svc := range parsed.Services {
		sv := Service{Name: name, Image: svc.Image, WorkingDir: svc.WorkingDir, Labels: svc.Labels}
		// Compose writes a check that is off as disable, or as the test NONE.
		if hc := svc.Healthcheck; hc != nil && !hc.Disable && len(hc.Test) > 0 && hc.Test[0] != "NONE" {
			sv.Healthcheck = true
		}
		if svc.Build != nil {
			sv.Context = svc.Build.Context
		}
		for _, p := range svc.Ports {
			// A port with no number, or a range, is chosen by docker, so it is not known here.
			if published, err := strconv.Atoi(p.Published); err == nil && published > 0 {
				sv.Ports = append(sv.Ports, Port{HostIP: p.HostIP, Published: published, Target: p.Target, Protocol: p.Protocol})
			}
		}
		for _, v := range svc.Volumes {
			if v.Type == "bind" {
				sv.Mounts = append(sv.Mounts, Mount{Source: v.Source, Target: v.Target})
			}
		}
		services = append(services, sv)
	}
	sort.Slice(services, func(i, j int) bool { return services[i].Name < services[j].Name })
	return services, nil
}

// Profiles lists the profiles defined by compose files, whether or not any
// service is enabled for them. The files are read as a stack would read them.
func Profiles(ctx context.Context, files []string) ([]string, error) {
	if len(files) == 0 {
		return []string{}, nil
	}
	return projectProfiles(ctx, Project{Files: files})
}

func parseProfiles(out []byte) []string {
	seen := map[string]bool{}
	var names []string
	for _, line := range strings.Split(string(out), "\n") {
		name := strings.TrimSpace(line)
		if name != "" && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	sort.Strings(names)
	if names == nil {
		names = []string{}
	}
	return names
}

// Status lists the stack's containers, including stopped ones.
func Status(ctx context.Context, st Project) ([]Container, error) {
	out, err := run(ctx, st, "ps", "--all", "--format", "json")
	if err != nil {
		return nil, err
	}
	return parseContainers(out)
}

// parseContainers accepts both a JSON array and one JSON object per line,
// because Compose has emitted both over time.
func parseContainers(out []byte) ([]Container, error) {
	trimmed := bytes.TrimSpace(out)
	if len(trimmed) == 0 {
		return []Container{}, nil
	}
	var raw []Container
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &raw); err != nil {
			return nil, fmt.Errorf("parse compose ps: %w", err)
		}
		return raw, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	for {
		var c Container
		if err := decoder.Decode(&c); err != nil {
			if err == io.EOF {
				return raw, nil
			}
			return nil, fmt.Errorf("parse compose ps: %w", err)
		}
		raw = append(raw, c)
	}
}

func run(ctx context.Context, st Project, args ...string) ([]byte, error) {
	out, err := st.Docker(ctx, append(baseArgs(st), args...)...)
	return []byte(out), err
}

// Docker runs the docker CLI. A failure reads "docker compose: <reason>", without
// the long list of arguments.
func (st Project) Docker(ctx context.Context, args ...string) (string, error) {
	if len(st.Files) == 0 {
		return "", errors.New("the stack has no compose files")
	}
	out, err := sysenv.Output(ctx, workDir(st), st.Env, "docker", args...)
	var failed *sysenv.Error
	if errors.As(err, &failed) {
		return "", fmt.Errorf("docker %s: %s", args[0], st.Redact(failed.Reason))
	}
	return out, err
}

// Resolved returns the stack's configuration as compose resolves it, as JSON.
// Paths in it are absolute, so they can be compared with repo locations.
func Resolved(ctx context.Context, st Project) ([]byte, error) {
	return run(ctx, st, "config", "--format", "json")
}

// servicePS excludes one-off commands such as a migration, which Compose ps
// reports as replicas even though they cannot serve traffic.
func (st Project) servicePS(ctx context.Context, args ...string) (string, error) {
	filters := []string{"ps", "--no-trunc",
		"--filter", "label=com.docker.compose.project=" + st.Name,
		"--filter", "label=com.docker.compose.oneoff=False",
	}
	return st.Docker(ctx, append(filters, args...)...)
}

// RemoveStrays stops and removes services left behind when a profile was
// disabled or an overlay stopped defining them.
func RemoveStrays(ctx context.Context, st Project, keep []string, log func(string)) error {
	out, err := st.servicePS(ctx, "-a", "--format", `{{.ID}}`+"\t"+`{{.Label "com.docker.compose.service"}}`)
	if err != nil {
		return fmt.Errorf("list containers: %w", err)
	}
	kept := map[string]bool{}
	for _, k := range keep {
		kept[k] = true
	}
	var strays, services []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		id, svc, ok := strings.Cut(line, "\t")
		if !ok || id == "" || kept[svc] {
			continue
		}
		strays = append(strays, id)
		services = append(services, svc)
	}
	if len(strays) == 0 {
		return nil
	}
	log("== removing containers no longer in the stack: " + strings.Join(services, ", "))
	return stopContainers(ctx, st, strays, log)
}

// ContainerLogs returns the last lines of a container's log, for reporting why
// it stopped.
func (st Project) ContainerLogs(ctx context.Context, name string, lines int) (string, error) {
	cmd := sysenv.Command(ctx, workDir(st), st.Env, "docker", "logs", "--tail", fmt.Sprint(lines), name)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("docker logs %s: %w", name, err)
	}
	return st.Redact(strings.TrimSpace(string(out))), nil
}

// StackServices lists the services a stack's files define as compose resolves
// them, with every profile enabled, so optional services are listed too.
func StackServices(ctx context.Context, st Project) ([]string, []Service, error) {
	profiles, err := projectProfiles(ctx, st)
	if err != nil {
		return nil, nil, err
	}
	st.Profiles = profiles
	services, err := Services(ctx, st)
	return profiles, services, err
}

func projectProfiles(ctx context.Context, st Project) ([]string, error) {
	out, err := run(ctx, st, "config", "--profiles")
	if err != nil {
		return nil, err
	}
	return parseProfiles(out), nil
}
