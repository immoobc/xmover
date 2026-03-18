// Package tray provides system tray functionality for X Mover.
// On Windows, it shows a tray icon with a right-click menu.
// On other platforms, it blocks until Quit is called.
package tray

// NewTrayApp creates a new TrayApp with the given URL and callbacks.
func NewTrayApp(url string, openFn func(string), quitFn func()) *TrayApp {
	return &TrayApp{
		URL:    url,
		OpenFn: openFn,
		QuitFn: quitFn,
		quit:   make(chan struct{}),
	}
}

// TrayApp holds the state for the system tray application.
type TrayApp struct {
	URL    string
	OpenFn func(string)
	QuitFn func()
	quit   chan struct{}
}
