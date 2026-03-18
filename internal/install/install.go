// Package install implements installation mode selection and management for
// X Mover. It supports two modes:
//   - Disposable_Mode: installs to a temporary directory with automatic cleanup on exit
//   - Permanent_Mode: installs to a standard application directory with session isolation
package install

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/xmover/xmover/internal/cleanup"
)

// Mode represents the installation mode.
type Mode string

const (
	DisposableMode Mode = "disposable"
	PermanentMode  Mode = "permanent"
)

// Config holds the resolved installation configuration.
type Config struct {
	Mode    Mode   `json:"mode"`
	BaseDir string `json:"baseDir"` // root directory for this installation
	DataDir string `json:"dataDir"` // directory for transferred files
}

// Manager handles installation mode logic and directory setup.
type Manager struct {
	config  *Config
	cleanup *cleanup.CleanupEngine // non-nil only in disposable mode
	mu      sync.Mutex
}

// NewManager creates an installation Manager for the given mode.
// In disposable mode it creates a temp directory and registers an exit hook.
// In permanent mode it creates a standard application directory.
func NewManager(mode Mode) (*Manager, error) {
	switch mode {
	case DisposableMode:
		return newDisposableManager()
	case PermanentMode:
		return newPermanentManager()
	default:
		return nil, fmt.Errorf("unknown install mode: %q", mode)
	}
}

// Config returns the resolved installation configuration.
func (m *Manager) Config() *Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.config
}

// CleanupEngine returns the cleanup engine (non-nil only in disposable mode).
func (m *Manager) CleanupEngine() *cleanup.CleanupEngine {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cleanup
}

// newDisposableManager sets up a temporary directory and registers cleanup hooks.
func newDisposableManager() (*Manager, error) {
	tmpDir, err := os.MkdirTemp("", "xmover-disposable-*")
	if err != nil {
		return nil, fmt.Errorf("create temp dir: %w", err)
	}

	dataDir := filepath.Join(tmpDir, "data")
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}

	ce, err := cleanup.NewCleanupEngine(tmpDir)
	if err != nil {
		return nil, fmt.Errorf("init cleanup engine: %w", err)
	}
	ce.RegisterExitHook()

	return &Manager{
		config: &Config{
			Mode:    DisposableMode,
			BaseDir: tmpDir,
			DataDir: dataDir,
		},
		cleanup: ce,
	}, nil
}

// newPermanentManager sets up a standard application directory.
func newPermanentManager() (*Manager, error) {
	baseDir, err := permanentBaseDir()
	if err != nil {
		return nil, fmt.Errorf("resolve permanent dir: %w", err)
	}

	if err := os.MkdirAll(baseDir, 0755); err != nil {
		return nil, fmt.Errorf("create permanent dir: %w", err)
	}

	dataDir := filepath.Join(baseDir, "data")
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}

	return &Manager{
		config: &Config{
			Mode:    PermanentMode,
			BaseDir: baseDir,
			DataDir: dataDir,
		},
	}, nil
}

// permanentBaseDir returns the standard application directory for the current OS.
func permanentBaseDir() (string, error) {
	switch runtime.GOOS {
	case "windows":
		appData := os.Getenv("LOCALAPPDATA")
		if appData == "" {
			return "", fmt.Errorf("LOCALAPPDATA not set")
		}
		return filepath.Join(appData, "XMover"), nil
	case "darwin":
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, "Library", "Application Support", "XMover"), nil
	default: // linux and others follow XDG
		dataHome := os.Getenv("XDG_DATA_HOME")
		if dataHome == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			dataHome = filepath.Join(home, ".local", "share")
		}
		return filepath.Join(dataHome, "xmover"), nil
	}
}

// Cleanup performs cleanup for disposable mode. No-op for permanent mode.
func (m *Manager) Cleanup() (*cleanup.CleanupResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.config.Mode != DisposableMode || m.cleanup == nil {
		return &cleanup.CleanupResult{}, nil
	}
	return m.cleanup.PerformCleanup()
}
