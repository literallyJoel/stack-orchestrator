package sysenv

import (
	"bufio"
	"errors"
	"io"
	"os/exec"
	"time"
)

// StartOutput streams stdout and, unless separately redirected, stderr.
// The wait function completes after the last line has been delivered.
func StartOutput(cmd *exec.Cmd, split bufio.SplitFunc, line func(string)) (func() error, error) {
	r, w := io.Pipe()
	cmd.Stdout = w
	if cmd.Stderr == nil {
		cmd.Stderr = w
	}
	// Descendants may inherit the output descriptor and outlive the command.
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		_ = r.Close()
		_ = w.Close()
		return nil, err
	}
	scanned := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(r)
		scanner.Buffer(make([]byte, 64*1024), 1024*1024)
		scanner.Split(split)
		for scanner.Scan() {
			line(scanner.Text())
		}
		_ = r.CloseWithError(scanner.Err())
		scanned <- scanner.Err()
	}()
	return func() error {
		err := cmd.Wait()
		_ = w.Close()
		return errors.Join(err, <-scanned)
	}, nil
}
