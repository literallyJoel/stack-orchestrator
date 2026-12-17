package compose

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
)

// The primitives a swap strategy replaces a service's containers with
// (docs/plugins/core-api.md, "Compose"). They act only on the project's own
// containers, and their output and errors are redacted like any compose
// command's.

// Alongside is a service's containers, by ID, around StartAlongside.
type Alongside struct {
	// Old are the containers that were there before.
	Old []string `json:"old"`
	// New are the containers it started.
	New []string `json:"new"`
}

// StartAlongside starts as many new containers of the service as it has, from
// its current configuration, and leaves the old ones running. With none, it
// starts the service as up would. Its dependencies are left alone.
func StartAlongside(ctx context.Context, st Project, service string, log func(string)) (Alongside, error) {
	old, err := serviceContainers(ctx, st, service)
	if err != nil {
		return Alongside{}, err
	}
	// --no-recreate keeps the old containers as they are, so the scale adds
	// new ones from the current configuration.
	args := []string{"up", "-d", "--no-deps", "--no-recreate"}
	if len(old) > 0 {
		args = append(args, "--scale", fmt.Sprintf("%s=%d", service, 2*len(old)))
	}
	startErr := commandWithSecrets(st, append(args, service)...)(ctx, log)
	// Even an interrupted start can leave replacements serving traffic.
	// Keep the inspection and any cleanup alive if the caller cancels.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	all, err := serviceContainers(cleanup, st, service)
	if err != nil {
		return Alongside{}, errors.Join(startErr, err)
	}
	started := slices.DeleteFunc(all, func(id string) bool { return slices.Contains(old, id) })
	if startErr == nil {
		startErr = ctx.Err()
	}
	if startErr != nil {
		if len(started) > 0 {
			startErr = errors.Join(startErr, StopContainers(cleanup, st, started, log))
		}
		return Alongside{}, startErr
	}
	return Alongside{Old: old, New: started}, nil
}

// serviceContainers lists the IDs of the service's containers, whatever their
// state.
func serviceContainers(ctx context.Context, st Project, service string) ([]string, error) {
	out, err := st.servicePS(ctx, "--all", "--quiet", "--filter", "label=com.docker.compose.service="+service)
	return strings.Fields(out), err
}

const waitInterval = time.Second

// WaitHealthy waits until every one of the containers is healthy, or running
// when it has no health check. It fails as soon as one is unhealthy or has
// stopped, or when timeout passes first.
func WaitHealthy(ctx context.Context, st Project, ids []string, timeout time.Duration) error {
	if err := ownContainers(ctx, st, ids); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeoutCause(ctx, timeout, fmt.Errorf("the containers were not healthy within %s", timeout))
	defer cancel()
	format := `{{.ID}} {{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}`
	for {
		out, err := st.Docker(ctx, append([]string{"inspect", "--format", format}, ids...)...)
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if err != nil {
			return err
		}
		waiting := false
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			id, state, _ := strings.Cut(line, " ")
			switch state {
			case "healthy", "running":
			case "unhealthy", "exited", "dead":
				return fmt.Errorf("container %.12s is %s", id, state)
			default:
				waiting = true
			}
		}
		if !waiting {
			return nil
		}
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(waitInterval):
		}
	}
}

// StopContainers stops the containers, each within its stop grace period, and
// removes them.
func StopContainers(ctx context.Context, st Project, ids []string, log func(string)) error {
	if err := ownContainers(ctx, st, ids); err != nil {
		return err
	}
	return stopContainers(ctx, st, ids, log)
}

// stopContainers takes IDs already matched to this project.
func stopContainers(ctx context.Context, st Project, ids []string, log func(string)) error {
	if err := st.dockerJob(append([]string{"stop"}, ids...)...)(ctx, log); err != nil {
		return err
	}
	return st.dockerJob(append([]string{"rm"}, ids...)...)(ctx, log)
}

// RunOneOff runs command in a new container of the service, with its image and
// environment, on the stack's network, and removes the container afterwards.
// Its dependencies are not started. It fails when the command does.
func RunOneOff(st Project, service string, command []string) jobs.Func {
	return func(ctx context.Context, log func(string)) error {
		label := "stack-orchestrator.run=" + rand.Text()
		args := []string{"run", "--rm", "--no-deps", "-T", "--label", label, service}
		err := commandWithSecrets(st, append(args, command...)...)(ctx, log)
		if ctx.Err() == nil {
			return err
		}
		// Terminating the Compose client can leave the command running in Docker.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		return errors.Join(err, stopOneOff(cleanup, st, label, log))
	}
}

func stopOneOff(ctx context.Context, st Project, label string, log func(string)) error {
	find := func() ([]string, error) {
		out, err := st.Docker(ctx, "ps", "--all", "--quiet", "--no-trunc",
			"--filter", "label=com.docker.compose.project="+st.Name, "--filter", "label="+label)
		return strings.Fields(out), err
	}
	ids, err := find()
	if err != nil || len(ids) == 0 {
		return err
	}
	stopErr := st.dockerJob(append([]string{"stop"}, ids...)...)(ctx, log)
	// Docker can acknowledge stop before --rm finishes, or remove the container
	// before stop sees it. In either case the final listing decides.
	for {
		left, err := find()
		if err != nil {
			return errors.Join(stopErr, err)
		}
		if len(left) == 0 {
			return nil
		}
		if stopErr != nil {
			return stopErr
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for one-off removal: %w", context.Cause(ctx))
		case <-time.After(waitInterval):
		}
	}
}

// ownContainers checks that each ID is the full ID of one of the project's
// containers, so a caller can act on no others.
func ownContainers(ctx context.Context, st Project, ids []string) error {
	if len(ids) == 0 {
		return errors.New("name at least one container")
	}
	out, err := st.Docker(ctx, "ps", "--all", "--quiet", "--no-trunc", "--filter", "label=com.docker.compose.project="+st.Name)
	if err != nil {
		return fmt.Errorf("list containers: %w", err)
	}
	own := strings.Fields(out)
	for _, id := range ids {
		if !slices.Contains(own, id) {
			return fmt.Errorf("%q is not a container of the stack", id)
		}
	}
	return nil
}
