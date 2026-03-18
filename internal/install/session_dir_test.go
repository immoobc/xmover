package install

import (
	"os"
	"path/filepath"
	"testing"
)

func newTestPermanentManager(t *testing.T) *Manager {
	t.Helper()
	tmpDir := t.TempDir()
	dataDir := filepath.Join(tmpDir, "data")
	os.MkdirAll(dataDir, 0755)
	return &Manager{
		config: &Config{
			Mode:    PermanentMode,
			BaseDir: tmpDir,
			DataDir: dataDir,
		},
	}
}

func TestNewSessionDir(t *testing.T) {
	mgr := newTestPermanentManager(t)

	sd, err := mgr.NewSessionDir("session-abc")
	if err != nil {
		t.Fatalf("NewSessionDir: %v", err)
	}

	if sd.SessionID() != "session-abc" {
		t.Errorf("SessionID = %q, want %q", sd.SessionID(), "session-abc")
	}

	// Directory should exist.
	if _, err := os.Stat(sd.Path()); err != nil {
		t.Errorf("session dir does not exist: %v", err)
	}

	// Path should be under data/sessions/.
	expected := filepath.Join(mgr.Config().DataDir, "sessions", "session-abc")
	if sd.Path() != expected {
		t.Errorf("Path = %q, want %q", sd.Path(), expected)
	}
}

func TestNewSessionDirEmptyID(t *testing.T) {
	mgr := newTestPermanentManager(t)
	_, err := mgr.NewSessionDir("")
	if err == nil {
		t.Error("expected error for empty session ID")
	}
}

func TestNewSessionDirDisposableModeRejects(t *testing.T) {
	mgr, err := NewManager(DisposableMode)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer os.RemoveAll(mgr.Config().BaseDir)

	_, err = mgr.NewSessionDir("session-1")
	if err == nil {
		t.Error("expected error when creating session dir in disposable mode")
	}
}

func TestSessionDirCleanup(t *testing.T) {
	mgr := newTestPermanentManager(t)

	sd, err := mgr.NewSessionDir("session-cleanup")
	if err != nil {
		t.Fatalf("NewSessionDir: %v", err)
	}

	// Write a file into the session dir.
	testFile := filepath.Join(sd.Path(), "received.pdf")
	if err := os.WriteFile(testFile, []byte("pdf-content"), 0644); err != nil {
		t.Fatalf("write file: %v", err)
	}

	// Cleanup should remove the session dir.
	if err := sd.Cleanup(); err != nil {
		t.Fatalf("Cleanup: %v", err)
	}

	if _, err := os.Stat(sd.Path()); !os.IsNotExist(err) {
		t.Error("session dir should not exist after cleanup")
	}

	// The application base dir should still exist.
	if _, err := os.Stat(mgr.Config().BaseDir); err != nil {
		t.Errorf("base dir should still exist: %v", err)
	}
}

func TestSessionDirIsolation(t *testing.T) {
	mgr := newTestPermanentManager(t)

	sd1, err := mgr.NewSessionDir("session-1")
	if err != nil {
		t.Fatalf("NewSessionDir 1: %v", err)
	}
	sd2, err := mgr.NewSessionDir("session-2")
	if err != nil {
		t.Fatalf("NewSessionDir 2: %v", err)
	}

	// Directories should be disjoint.
	if !sd1.IsDisjointFrom(sd2) {
		t.Error("session dirs should be disjoint")
	}
	if !sd2.IsDisjointFrom(sd1) {
		t.Error("session dirs should be disjoint (reverse)")
	}

	// Write files in each session dir.
	os.WriteFile(filepath.Join(sd1.Path(), "file1.txt"), []byte("a"), 0644)
	os.WriteFile(filepath.Join(sd2.Path(), "file2.txt"), []byte("b"), 0644)

	// Cleaning session 1 should not affect session 2.
	if err := sd1.Cleanup(); err != nil {
		t.Fatalf("Cleanup sd1: %v", err)
	}

	if _, err := os.Stat(filepath.Join(sd2.Path(), "file2.txt")); err != nil {
		t.Error("session 2 file should still exist after session 1 cleanup")
	}
}

func TestSessionDirSameIDNotDisjoint(t *testing.T) {
	mgr := newTestPermanentManager(t)

	sd1, _ := mgr.NewSessionDir("same-id")
	sd2, _ := mgr.NewSessionDir("same-id")

	if sd1.IsDisjointFrom(sd2) {
		t.Error("same session ID should not be disjoint")
	}
}
