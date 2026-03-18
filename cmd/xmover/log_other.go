//go:build !windows

package main

func setupLogging() {
	// On non-Windows, log to stderr (default).
}
