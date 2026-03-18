package install

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNewManagerDisposable(t *testing.T) {
	mgr, err := NewManager(DisposableMode)
	if err != nil {
		t.Fatalf("NewManager(disposable): %v", err)
	}
	defer os.RemoveAll(mgr.Config().BaseDir)

	cfg := mgr.Config()
	if cfg.Mode != DisposableMode {
		t.Errorf("mode = %q, want %q", cfg.Mode, DisposableMode)
	}
	if cfg.BaseDir == "" {
		t.Error("BaseDir is empty")
	}
	if cfg.DataDir == "" {
		t.Error("DataDir is empty")
	}
	// DataDir should be under BaseDir.
	if rel, err := filepath.Rel(cfg.BaseDir, cfg.DataDir); err != nil || rel == ".." || rel[:2] == ".." {
		t.Errorf("DataDir %q not under BaseDir %q", cfg.DataDir, cfg.BaseDir)
	}
	// Cleanup engine should be set.
	if mgr.CleanupEngine() == nil {
		t.Error("CleanupEngine is nil in disposable mode")
	}
	// Directories should exist.
	if _, err := os.Stat(cfg.BaseDir); err != nil {
		t.Errorf("BaseDir does not exist: %v", err)
	}
	if _, err := os.Stat(cfg.DataDir); err != nil {
		t.Errorf("DataDir does not exist: %v", err)
	}
}

func TestNewManagerPermanent(t *testing.T) {
	// Override the permanent base dir by using a temp dir.
	tmpDir := t.TempDir()
	mgr := &Manager{
		config: &Config{
			Mode:    PermanentMode,
			BaseDir: tmpDir,
			DataDir: filepath.Join(tmpDir, "data"),
		},
	}
	os.MkdirAll(mgr.Config().DataDir, 0755)

	cfg := mgr.Config()
	if cfg.Mode != PermanentMode {
		t.Errorf("mode = %q, want %q", cfg.Mode, PermanentMode)
	}
	if mgr.CleanupEngine() != nil {
		t.Error("CleanupEngine should be nil in permanent mode")
	}
}

func TestNewManagerInvalidMode(t *testing.T) {
	_, err := NewManager(Mode("invalid"))
	if err == nil {
		t.Error("expected error for invalid mode")
	}
}

func TestDisposableCleanup(t *testing.T) {
	mgr, err := NewManager(DisposableMode)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer os.RemoveAll(mgr.Config().BaseDir)

	// Create some files in the data dir.
	testFile := filepath.Join(mgr.Config().DataDir, "test.txt")
	if err := os.WriteFile(testFile, []byte("hello"), 0644); err != nil {
		t.Fatalf("write test file: %v", err)
	}

	result, err := mgr.Cleanup()
	if err != nil {
		t.Fatalf("Cleanup: %v", err)
	}
	if result.FilesDeleted == 0 {
		t.Error("expected files to be deleted")
	}

	// The data dir contents should be gone.
	entries, _ := os.ReadDir(mgr.Config().BaseDir)
	if len(entries) != 0 {
		t.Errorf("expected empty base dir after cleanup, got %d entries", len(entries))
	}
}

func TestPermanentCleanupIsNoop(t *testing.T) {
	tmpDir := t.TempDir()
	mgr := &Manager{
		config: &Config{
			Mode:    PermanentMode,
			BaseDir: tmpDir,
			DataDir: filepath.Join(tmpDir, "data"),
		},
	}

	result, err := mgr.Cleanup()
	if err != nil {
		t.Fatalf("Cleanup: %v", err)
	}
	if result.FilesDeleted != 0 {
		t.Errorf("permanent cleanup should be no-op, got %d files deleted", result.FilesDeleted)
	}
}
