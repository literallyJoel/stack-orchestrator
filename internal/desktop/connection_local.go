package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/literallyJoel/stack-orchestrator/internal/server"
)

// ownExecutable is this app's binary, which it runs as its local server.
func ownExecutable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return exe, nil
}

// localRestartPoll is how often the app asks whether the jobs that keep the
// server on this computer on an older build have ended.
const localRestartPoll = 5 * time.Second

// dialLocal connects to the server on this computer, starting one in the
// background if none is running. A server the app started from a binary that
// has since been replaced, by an update or a rebuild, is restarted. While jobs
// run on it, it is used as it is, and restartPending is true:
// restartWhenIdle restarts it once they end.
func (c *Conn) dialLocal(ctx context.Context, onEvent func(string, json.RawMessage)) (client *rpc.Client, restartPending bool, err error) {
	exe, err := ownExecutable()
	if err != nil {
		return nil, false, err
	}
	for attempt := 0; ; attempt++ {
		conn, err := server.EnsureRunning(ctx, c.appDir, exe, "serve")
		if err != nil {
			return nil, false, err
		}
		client, err := rpc.NewClient(ctx, conn, onEvent)
		var pe *rpc.ProtocolError
		switch {
		case errors.As(err, &pe):
			if attempt > 0 || pe.Hello.Executable != exe {
				return nil, false, fmt.Errorf("%w. Stop the server on this computer and try again", err)
			}
			// The same binary path, speaking another protocol: an older build
			// that is still running. Nothing newer can ask it to stop politely.
			if err := stopProcess(ctx, c.appDir, pe.Hello.PID); err != nil {
				return nil, false, err
			}
			continue
		case err != nil:
			return nil, false, err
		}
		if attempt > 0 || !replaced(exe, client.Hello()) {
			return client, false, nil
		}
		if runningJobs(ctx, client) > 0 {
			return client, true, nil
		}
		if err := client.Call(ctx, "ServerService.Stop", nil, false); err != nil {
			log.Printf("The server on this computer runs an older build, and was not restarted: %v", err)
			return client, false, nil
		}
		client.Close()
		if err := server.WaitStopped(ctx, c.appDir); err != nil {
			return nil, false, err
		}
	}
}

// runningJobs is how many jobs run on the server, or 0 when it can't say.
func runningJobs(ctx context.Context, client *rpc.Client) int {
	ctx, cancel := context.WithTimeout(ctx, callWait)
	defer cancel()
	var info server.ServerInfo
	if err := client.Call(ctx, "ServerService.Info", &info); err != nil {
		return 0
	}
	return info.RunningJobs
}

// restartWhenIdle reconnects once the jobs that kept the server on this
// computer on an older build have ended, so dialLocal restarts it with this
// one.
func (c *Conn) restartWhenIdle(ctx context.Context, session *serverSession) {
	tick := time.NewTicker(localRestartPoll)
	defer tick.Stop()
	for runningJobs(ctx, session.Client) > 0 {
		select {
		case <-ctx.Done():
			return
		case <-session.Done():
			return
		case <-tick.C:
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client == session {
		c.wake()
	}
}

// replaced reports whether the server runs this app's binary as it was before
// the file was replaced.
func replaced(exe string, h rpc.Hello) bool {
	if h.Executable != exe {
		return false
	}
	info, err := os.Stat(exe)
	return err == nil && info.ModTime().UnixNano() != h.ExecutableModTime
}

func stopProcess(ctx context.Context, appDir string, pid int) error {
	if pid <= 0 {
		return errors.New("the running server did not say which process it is")
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return fmt.Errorf("stop the old server: %w", err)
	}
	return server.WaitStopped(ctx, appDir)
}
