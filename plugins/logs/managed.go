package main

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/sysenv"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/logging"
)

//go:embed managed/compose.yaml
var composeFile []byte

//go:embed managed/normalize.vrl
var normalize string

var projectName = regexp.MustCompile("^[a-z0-9][a-z0-9_-]*$")

// One Docker source per project keeps unrelated containers out of the collector.
func vectorConfig(c settings) ([]byte, error) {
	if len(c.Projects) == 0 || len(c.Projects) > 64 {
		return nil, errors.New("Choose between 1 and 64 Compose projects to collect in Logs settings.")
	}
	sources := map[string]any{}
	inputs := []string{}
	for i, name := range c.Projects {
		if !projectName.MatchString(name) || slices.Contains(c.Projects[:i], name) {
			return nil, errors.New("Check the Compose project names in Logs settings.")
		}
		id := "project" + strconv.Itoa(i)
		sources[id] = map[string]any{"type": "docker_logs", "include_labels": []string{"com.docker.compose.project=" + name}}
		inputs = append(inputs, id)
	}
	// Project and service names are validated before interpolation. A nil
	// slice must become an empty VRL array rather than JSON null.
	list := func(names []string) string {
		data, _ := json.Marshal(append([]string{}, names...))
		return string(data)
	}
	vrl := strings.NewReplacer("SENSITIVE", logging.SensitivePattern, "PROJECTS", list(c.Projects), "EXCLUDED", list(c.Exclude)).Replace(normalize)
	return json.MarshalIndent(map[string]any{
		"sources":    sources,
		"transforms": map[string]any{"compose": map[string]any{"type": "remap", "inputs": inputs, "source": vrl, "drop_on_error": true}},
		"sinks": map[string]any{"victoria": map[string]any{
			"inputs": []string{"compose"}, "type": "elasticsearch", "api_version": "v8", "compression": "gzip",
			"endpoints": []string{"http://store:9428/insert/elasticsearch/"}, "healthcheck": map[string]bool{"enabled": false},
			"query": map[string]string{"_msg_field": "message", "_time_field": "timestamp", "_stream_fields": "project,service,container"},
		}},
	}, "", "  ")
}

type project struct {
	dir string
	cfg settings
}

func (p project) run(ctx context.Context, action string, args ...string) (string, error) {
	id := fmt.Sprintf("so-logs-%x", sha256.Sum256([]byte(p.dir)))[:24]
	env := []string{
		"LOG_GROUP=" + strconv.Itoa(os.Getgid()),
		"LOG_DAYS=" + strconv.Itoa(p.cfg.RetentionDays),
		"LOG_GIB=" + strconv.Itoa(p.cfg.DiskGiB),
	}
	compose := []string{"compose", "-p", id, "-f", "compose.yaml", action}
	cmd := sysenv.Command(ctx, p.dir, env, "docker", append(compose, args...)...)
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return "", &composeError{action: action, cause: err}
	}
	return strings.TrimSpace(string(out)), nil
}

type composeError struct {
	action string
	cause  error
}

func (e *composeError) Unwrap() error { return e.cause }

// Warnings reach remote clients. Docker's stderr may contain credentials or host paths.
func (e *composeError) Error() string {
	switch {
	case errors.Is(e.cause, exec.ErrNotFound):
		return "Logs couldn't find the Docker CLI. Check the server's PATH and restart Logs."
	case errors.Is(e.cause, context.DeadlineExceeded):
		return "Docker Compose timed out. Check Docker on the server and restart Logs."
	case errors.Is(e.cause, os.ErrPermission):
		return "Logs doesn't have permission to run Docker on the server."
	}
	if exit, ok := errors.AsType[*exec.ExitError](e.cause); ok {
		reason := strings.ToLower(string(exit.Stderr))
		switch {
		case strings.Contains(reason, "permission denied"):
			return "Docker reported a permission error. Check access to the Docker socket and log files."
		case strings.Contains(reason, "no space left on device"):
			return "Docker ran out of disk space on the server. Free space and restart Logs."
		case strings.Contains(reason, "cannot connect to the docker daemon"):
			return "Logs couldn't reach Docker. Check that Docker is running on the server."
		}
		return fmt.Sprintf("Docker Compose %s failed (%s). Check Docker Compose on the server.", e.action, exit)
	}
	return "Logs couldn't run Docker Compose on the server."
}

func (p project) running(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := p.run(ctx, "ps", "--status", "running", "--services")
	services := strings.Fields(out)
	return err == nil && slices.Contains(services, "store") && slices.Contains(services, "collector")
}

func (p project) watch(ctx context.Context, warn func(string)) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	healthy := true
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if running := p.running(ctx); running != healthy {
				healthy = running
				if healthy {
					warn("")
				} else {
					warn("The managed log containers are unavailable. Check Docker and restart Logs.")
				}
			}
		}
	}
}

func (p project) start(ctx context.Context) (endpoint string, err error) {
	cfg, err := vectorConfig(p.cfg)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(p.dir, "compose.yaml"), composeFile, 0600); err != nil {
		return "", errors.New("Could not write the managed logging configuration.")
	}
	// The collector runs without capabilities and needs group access to this non-secret file.
	path := filepath.Join(p.dir, "vector.json")
	if os.WriteFile(path, cfg, 0600) != nil || os.Chmod(path, 0640) != nil { // #nosec G302
		return "", errors.New("Could not write the Vector configuration.")
	}
	// Compose can create only part of the project before failing or timing out.
	defer func() {
		if err != nil {
			_ = p.stop()
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if _, err := p.run(ctx, "up", "--detach", "--force-recreate", "--wait", "--wait-timeout", "60"); err != nil {
		return "", err
	}
	addr, err := p.run(ctx, "port", "store", "9428")
	if err != nil {
		return "", err
	}
	host, _, parseErr := net.SplitHostPort(addr)
	if parseErr != nil || host != "127.0.0.1" {
		return "", errors.New("Could not find the local VictoriaLogs port.")
	}
	return "http://" + addr, nil
}

// The named data volume survives a restart, settings change or plugin upgrade.
func (p project) stop() error {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	_, err := p.run(ctx, "down", "--timeout", "2")
	return err
}
