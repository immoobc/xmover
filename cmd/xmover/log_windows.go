//go:build windows

package main

import (
	"log"
	"os"
	"path/filepath"
)

func setupLogging() {
	// Log to file next to the executable.
	exe, err := os.Executable()
	if err != nil {
		return
	}
	logPath := filepath.Join(filepath.Dir(exe), "xmover.log")
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return
	}
	log.SetOutput(f)
}
