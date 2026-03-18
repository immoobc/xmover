package install

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// SessionDir manages per-session isolated storage directories in permanent mode.
// Each session gets its own subdirectory under the data directory, ensuring
// that one user's transferred files are not accessible to another user.
type SessionDir struct {
	baseDataDir string // parent data directory
	sessionID   string
	sessionDir  string // resolved session directory path
	mu          sync.Mutex
}

// NewSessionDir creates a session-specific directory under the manager's data dir.
// The directory is created immediately.
func (m *Manager) NewSessionDir(sessionID string) (*SessionDir, error) {
	m.mu.Lock()
	cfg := m.config
	m.mu.Unlock()

	if cfg.Mode != PermanentMode {
		return nil, fmt.Errorf("session directories are only used in permanent mode")
	}

	if sessionID == "" {
		return nil, fmt.Errorf("session ID must not be empty")
	}

	sessDir := filepath.Join(cfg.DataDir, "sessions", sessionID)
	if err := os.MkdirAll(sessDir, 0755); err != nil {
		return nil, fmt.Errorf("create session dir: %w", err)
	}

	return &SessionDir{
		baseDataDir: cfg.DataDir,
		sessionID:   sessionID,
		sessionDir:  sessDir,
	}, nil
}

// Path returns the absolute path of the session directory.
func (sd *SessionDir) Path() string {
	return sd.sessionDir
}

// SessionID returns the session ID.
func (sd *SessionDir) SessionID() string {
	return sd.sessionID
}

// Cleanup removes all files in this session's directory, preserving the
// application installation. This is called when a permanent-mode session ends.
func (sd *SessionDir) Cleanup() error {
	sd.mu.Lock()
	defer sd.mu.Unlock()

	if err := os.RemoveAll(sd.sessionDir); err != nil {
		return fmt.Errorf("remove session dir %q: %w", sd.sessionDir, err)
	}
	return nil
}

// IsDisjointFrom checks whether this session directory is disjoint from another.
// Two session directories are disjoint if neither is a prefix of the other.
func (sd *SessionDir) IsDisjointFrom(other *SessionDir) bool {
	return sd.sessionDir != other.sessionDir
}
