package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"runtime"
	"syscall"

	"github.com/literallyJoel/stack-orchestrator/internal/shell"
	"github.com/literallyJoel/stack-orchestrator/internal/sysenv"
)

// Tailscale SSH check mode emits a single-use link on stderr, then waits
// for approval on that same SSH connection. Never put the link in logs,
// connection errors or the updater's command output.
var checkURL = regexp.MustCompile(`^https://login\.tailscale\.com/a/[a-zA-Z0-9_-]+$`)

func checkMessages(stderr io.Reader, out io.Writer, open func(string) error) error {
	reader := bufio.NewReader(stderr)
	// Forward long diagnostics in chunks, matching banners only at line starts.
	continuation := false
	for {
		line, err := reader.ReadSlice('\n')
		link, check := bytes.CutPrefix(bytes.TrimSpace(line), []byte("# To authenticate, visit:"))
		link = bytes.TrimSpace(link)
		switch {
		case continuation || !check:
			if _, writeErr := out.Write(line); writeErr != nil {
				return writeErr
			}
		case open == nil:
			return errors.New("choose Connect in the server picker to verify your Tailscale SSH login")
		case err == bufio.ErrBufferFull || !checkURL.Match(link):
			return errors.New("Tailscale SSH returned an unrecognised verification link")
		case open(string(link)) != nil:
			return errors.New("could not open your browser to verify your Tailscale SSH login")
		default:
			open = nil
		}
		continuation = err == bufio.ErrBufferFull
		if err == io.EOF {
			return nil
		}
		if err != nil && !continuation {
			return err
		}
	}
}

func openCheck(link string) error {
	command := "xdg-open"
	if runtime.GOOS == "darwin" {
		command = "open"
	}
	// xdg-open can start the browser itself. Keep it outside the process
	// group the desktop stops when it closes the connection.
	cmd := sysenv.Command(context.Background(), "", nil, command, link)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Run()
}

const (
	interactiveDial = "connect"
	batchDial       = "batch"
	remoteCommand   = "run"
)

func ssh(ctx context.Context, dest, command, mode string, in io.Reader, out, diagnostic io.Writer) int {
	bin, err := cli()
	if err != nil {
		fmt.Fprintln(diagnostic, err)
		return 255
	}
	cmd := sysenv.Command(ctx, "", nil, bin, "ssh", dest, "-T",
		"-o", "BatchMode=yes", "-o", "ConnectTimeout=15",
		"-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=3",
		"sh -lc "+shell.Quote(command))
	// The desktop owns a dial's process group. Standalone commands need their
	// own so cancellation also stops Tailscale's SSH proxy holding stderr open.
	if mode == remoteCommand {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	}
	cmd.Stdin, cmd.Stdout = in, out
	stderr, err := cmd.StderrPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		fmt.Fprintln(diagnostic, err)
		return 255
	}
	var open func(string) error
	if mode == interactiveDial {
		open = openCheck
	}
	if err := checkMessages(stderr, diagnostic, open); err != nil {
		_ = cmd.Cancel()
		_ = cmd.Wait()
		fmt.Fprintln(diagnostic, err)
		return 255
	}
	var exit *exec.ExitError
	if err := cmd.Wait(); err != nil {
		if errors.As(err, &exit) && exit.ExitCode() >= 0 {
			return exit.ExitCode()
		}
		return 255
	}
	return 0
}
