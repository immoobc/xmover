//go:build !windows

package cleanup

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const manifestName = ".xmover_deferred_cleanup"

// scheduleDeferredDeletion writes paths to a manifest file in the system temp
// directory. On next launch the application can read this manifest and retry
// deletion. This is the Unix fallback for Windows MoveFileEx.
func scheduleDeferredDeletion(paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	manifestPath := filepath.Join(os.TempDir(), manifestName)
	f, err := os.OpenFile(manifestPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("open manifest: %w", err)
	}
	defer f.Close()

	_, err = f.WriteString(strings.Join(paths, "\n") + "\n")
	if err != nil {
		return fmt.Errorf("write manifest: %w", err)
	}
	return nil
}
