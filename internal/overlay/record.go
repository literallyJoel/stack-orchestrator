package overlay

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/fspath"
	"github.com/literallyJoel/stack-orchestrator/internal/store"
)

// RecordName is the file, beside an overlay's worktrees, that holds the
// overlay's definition. It lets the definition come back if the workspace
// settings are lost while the worktrees remain.
const RecordName = "overlay.json"

// A definition update spans the primary settings and its recovery record.
var recordsMu sync.Mutex

func RecordPath(root, overlayID string) string {
	return filepath.Join(Dir(root, overlayID), RecordName)
}

// RecoveryRecordError means the definition committed to workspace settings but
// its copy beside the worktrees could not be updated.
type RecoveryRecordError struct {
	Overlay string
	Err     error
}

func (e *RecoveryRecordError) Error() string {
	return fmt.Sprintf("overlay %s saved in settings, but writing its recovery record failed: %v", e.Overlay, e.Err)
}

func (e *RecoveryRecordError) Unwrap() error { return e.Err }

// Define creates or edits an overlay and refreshes its recovery record.
func Define(root, id string, fn func(o *config.Overlay, exists bool) error) error {
	recordsMu.Lock()
	defer recordsMu.Unlock()
	if err := fspath.ValidateComponent(id); err != nil {
		return err
	}
	var next config.Overlay
	if err := config.UpdateSettings(root, func(set *config.Settings) error {
		o, exists := set.LookupOverlay(id)
		if !exists {
			o = config.Overlay{ID: id}
		}
		if err := fn(&o, exists); err != nil {
			return err
		}
		if o.ID != id {
			return fmt.Errorf("overlay ID changed from %q to %q", id, o.ID)
		}
		if err := o.ValidatePaths(); err != nil {
			return err
		}
		set.PutOverlay(o)
		next = o
		return nil
	}); err != nil {
		return err
	}
	if err := store.WriteJSON(RecordPath(root, id), next); err != nil {
		return &RecoveryRecordError{Overlay: id, Err: err}
	}
	return nil
}

func readRecord(root, overlayID string) (config.Overlay, bool) {
	var o config.Overlay
	if err := store.ReadJSON(RecordPath(root, overlayID), &o); err != nil || o.ID != overlayID || o.ValidatePaths() != nil {
		return config.Overlay{}, false
	}
	return o, true
}

func removeRecordIfEmpty(root, overlayID string) error {
	recordsMu.Lock()
	defer recordsMu.Unlock()
	dir := Dir(root, overlayID)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Name() != RecordName {
			return nil
		}
	}
	if err := os.Remove(RecordPath(root, overlayID)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Remove(dir)
}

// Forget removes a deleted overlay's record when no worktrees are left beside
// it, so an overlay that never had any is not offered back as an orphan.
func Forget(root, overlayID string) error {
	if err := fspath.ValidateComponent(overlayID); err != nil {
		return err
	}
	return removeRecordIfEmpty(root, overlayID)
}
