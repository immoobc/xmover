// Package cleanup implements the CleanupEngine which handles disposable mode
// cleanup: isolated directory management, exit hooks, and deferred deletion
// for locked files.
package cleanup

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
)

// CleanupResult holds the outcome of a cleanup operation.
type CleanupResult struct {
	FilesDeleted     int      `json:"filesDeleted"`
	BytesFreed       int64    `json:"bytesFreed"`
	PendingDeletions []string `json:"pendingDeletions"`
}

// CleanupEngine handles disposable mode cleanup. All temporary data is stored
// under a single isolated base directory to facilitate complete removal.
type CleanupEngine struct {
	baseDir        string
	mu             sync.Mutex
	hookRegistered bool
	onCleanup      func() // optional callback after cleanup (for testing)
}

// NewCleanupEngine creates a CleanupEngine rooted at the given base directory.
// The directory is created if it does not exist.
func NewCleanupEngine(baseDir string) (*CleanupEngine, error) {
	abs, err := filepath.Abs(baseDir)
	if err != nil {
		return nil, fmt.Errorf("resolve base dir: %w", err)
	}
	if err := os.MkdirAll(abs, 0755); err != nil {
		return nil, fmt.Errorf("create base dir: %w", err)
	}
	return &CleanupEngine{baseDir: abs}, nil
}

// BaseDir returns the absolute path of the isolated directory.
func (ce *CleanupEngine) BaseDir() string {
	return ce.baseDir
}

// EnsurePathInBaseDir validates that the given path resolves to a location
// within the isolated base directory. Returns an error if the path escapes.
func (ce *CleanupEngine) EnsurePathInBaseDir(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolve path: %w", err)
	}
	// Normalize both paths with a trailing separator for prefix comparison.
	base := ce.baseDir + string(filepath.Separator)
	// The path is valid if it equals the base dir or is under it.
	if abs != ce.baseDir && !strings.HasPrefix(abs, base) {
		return fmt.Errorf("path %q is outside base dir %q", abs, ce.baseDir)
	}
	return nil
}

// RegisterExitHook sets up OS signal handlers (SIGINT, SIGTERM) so that
// PerformCleanup runs automatically when the process is interrupted.
// It is safe to call multiple times; only the first call registers the hook.
func (ce *CleanupEngine) RegisterExitHook() {
	ce.mu.Lock()
	defer ce.mu.Unlock()
	if ce.hookRegistered {
		return
	}
	ce.hookRegistered = true

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		<-sigCh
		_, _ = ce.PerformCleanup()
		if ce.onCleanup != nil {
			ce.onCleanup()
		}
		os.Exit(0)
	}()
}

// PerformCleanup deletes all files and directories inside the isolated base
// directory. Files that cannot be removed (e.g. locked by another process)
// are scheduled for deferred deletion via ScheduleDeferredDeletion.
func (ce *CleanupEngine) PerformCleanup() (*CleanupResult, error) {
	ce.mu.Lock()
	defer ce.mu.Unlock()

	result := &CleanupResult{}

	entries, err := os.ReadDir(ce.baseDir)
	if err != nil {
		if os.IsNotExist(err) {
			return result, nil
		}
		return nil, fmt.Errorf("read base dir: %w", err)
	}

	for _, entry := range entries {
		entryPath := filepath.Join(ce.baseDir, entry.Name())
		freed, count, failedPaths := removeAll(entryPath)
		result.FilesDeleted += count
		result.BytesFreed += freed

		if len(failedPaths) > 0 {
			// Schedule locked files for deletion on next startup.
			_ = scheduleDeferredDeletion(failedPaths)
			result.PendingDeletions = append(result.PendingDeletions, failedPaths...)
		}
	}

	return result, nil
}

// ScheduleDeferredDeletion schedules the given paths for deletion on next
// system startup. On Windows this uses MoveFileEx with MOVEFILE_DELAY_UNTIL_REBOOT.
// On Unix it writes paths to a cleanup manifest checked on next launch.
func (ce *CleanupEngine) ScheduleDeferredDeletion(paths []string) error {
	return scheduleDeferredDeletion(paths)
}

// removeAll recursively removes a path, collecting sizes and counting files.
// Returns (bytesFreed, filesDeleted, failedPaths).
func removeAll(path string) (int64, int, []string) {
	info, err := os.Lstat(path)
	if err != nil {
		return 0, 0, nil
	}

	if !info.IsDir() {
		size := info.Size()
		if err := os.Remove(path); err != nil {
			return 0, 0, []string{path}
		}
		return size, 1, nil
	}

	// Directory: recurse into children first.
	entries, err := os.ReadDir(path)
	if err != nil {
		return 0, 0, []string{path}
	}

	var totalFreed int64
	var totalCount int
	var failed []string

	for _, entry := range entries {
		childPath := filepath.Join(path, entry.Name())
		freed, count, childFailed := removeAll(childPath)
		totalFreed += freed
		totalCount += count
		failed = append(failed, childFailed...)
	}

	// Try to remove the now-empty directory.
	if err := os.Remove(path); err != nil {
		failed = append(failed, path)
	}

	return totalFreed, totalCount, failed
}
