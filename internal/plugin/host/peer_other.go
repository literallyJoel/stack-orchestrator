//go:build !linux && !darwin

package host

import (
	"errors"
	"net"
)

// peerPID is unsupported: Windows has no peer-process check.
func peerPID(*net.UnixConn) (int, error) { return 0, errors.ErrUnsupported }
