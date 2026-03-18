//go:build !windows

package tray

// Run blocks until Quit is called. On non-Windows platforms there is no
// system tray — the user interacts via the terminal.
func (t *TrayApp) Run() {
	<-t.quit
}

// Quit unblocks Run.
func (t *TrayApp) Quit() {
	select {
	case <-t.quit:
	default:
		close(t.quit)
	}
}
