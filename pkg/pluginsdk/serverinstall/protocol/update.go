// Package protocol defines the standalone server's update output. Both
// the desktop app and older remote installations speak this line protocol.
package protocol

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const ExitJobsRunning = 4

// Fields reads the "name: value" lines a command printed on the host, after
// whatever the login shell printed.
func Fields(out string) map[string]string {
	values := map[string]string{}
	for line := range strings.Lines(out) {
		if name, value, ok := strings.Cut(strings.TrimSpace(line), ": "); ok {
			values[name] = value
		}
	}
	return values
}

// UpdateCheck is what a release server says before it is updated.
type UpdateCheck struct {
	// Running is the version the server runs, and Jobs how many jobs run on it.
	Running string
	Jobs    int
}

func (c UpdateCheck) Write(w io.Writer, latest, url string) {
	_, _ = fmt.Fprintf(w, "running: %s\nlatest: %s\nrelease: %s\njobs: %d\n", c.Running, latest, url, c.Jobs)
}

func ReadCheck(out string) (UpdateCheck, error) {
	values := Fields(out)
	jobs, err := strconv.Atoi(values["jobs"])
	if err != nil || values["running"] == "" {
		return UpdateCheck{}, errors.New("the server did not say which version it runs and how many jobs are running")
	}
	return UpdateCheck{Running: values["running"], Jobs: jobs}, nil
}

func WriteDownload(w io.Writer, version, staged string) {
	_, _ = fmt.Fprintf(w, "version: %s\nstaged: %s\n", version, staged)
}

func ReadDownload(out string) (string, error) {
	staged := Fields(out)["staged"]
	if staged == "" {
		return "", errors.New("the server did not say where it saved the update")
	}
	return staged, nil
}

func WriteInstall(w io.Writer, version, restart string) {
	_, _ = fmt.Fprintf(w, "installed: %s\nrestart: %s\n", version, restart)
}

func ReadRestart(out string) string { return Fields(out)["restart"] }
