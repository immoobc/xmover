//go:build !windows

package main

func setupLogging() {
	// On non-Windows, log to stderr (default).
}

func runTray() {
	// No tray on non-Windows — just block forever (server runs in background goroutine).
	select {}
}

func quitTray() {
	// No-op on non-Windows; process exits via signal handler.
}
