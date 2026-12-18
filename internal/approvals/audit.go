package approvals

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"sync"
	"time"
)

// AuditEntry records one call. It never holds the token, and env values are
// reduced to their names before they reach here.
type AuditEntry struct {
	Time   time.Time `json:"time"`
	Client string    `json:"client"`
	// Caller is who passed the call to the server: app, cli or plugin:<id>
	// (identity.Caller). It is empty for an agent's call straight to the MCP
	// server, and for the server's own notes.
	Caller string `json:"caller,omitempty"`
	Tool   string `json:"tool"`
	Tier   string `json:"tier"`
	// Result is how the call ended: one of the Result values, or "" for a note.
	Result  Result `json:"result"`
	Outcome string `json:"outcome"`
	Summary string `json:"summary"`
}

type Result string

const (
	ResultOK       Result = "ok"
	ResultDeclined Result = "declined"
	ResultFailed   Result = "failed"
)

// AuditLog keeps every call in a file, one JSON entry per line. It is for the
// user to read, so it holds only summaries.
type AuditLog struct {
	Path string
	mu   sync.Mutex
}

func (l *AuditLog) Append(e AuditEntry) error {
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	f, err := os.OpenFile(l.Path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	return errors.Join(err, f.Close())
}

// Recent returns up to limit entries, newest first. Lines that cannot be read
// are left out, so one bad line does not hide the rest.
func (l *AuditLog) Recent(limit int) ([]AuditEntry, error) {
	all := []AuditEntry{}
	if limit <= 0 {
		return all, nil
	}
	f, err := os.Open(l.Path)
	if errors.Is(err, os.ErrNotExist) {
		return all, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	// The log only grows. Take a snapshot of its end between appends,
	// then let writers continue while we decode it.
	l.mu.Lock()
	end, err := f.Seek(0, io.SeekEnd)
	l.mu.Unlock()
	if err != nil {
		return nil, err
	}
	// Start with the tail and widen it if there aren't enough valid entries.
	buf := make([]byte, 32<<10)
	for size := int64(len(buf)); ; size *= 2 {
		start := max(0, end-size)
		sc := bufio.NewScanner(io.NewSectionReader(f, start, end-start))
		sc.Buffer(buf, 1<<20)
		if start != 0 {
			sc.Scan() // The first line may be incomplete.
		}
		all = all[:0]
		for sc.Scan() {
			var e AuditEntry
			if json.Unmarshal(sc.Bytes(), &e) == nil {
				all = append(all, e)
			}
		}
		if len(all) >= limit || start == 0 || sc.Err() != nil {
			slices.Reverse(all)
			return all[:min(limit, len(all))], sc.Err()
		}
	}
}
