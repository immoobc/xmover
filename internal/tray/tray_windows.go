//go:build windows

package tray

import (
	"fyne.io/systray"
)

// Run starts the system tray icon. This blocks until the tray exits.
func (t *TrayApp) Run() {
	systray.Run(t.onReady, t.onExit)
}

// Quit requests the tray to exit.
func (t *TrayApp) Quit() {
	systray.Quit()
}

func (t *TrayApp) onReady() {
	systray.SetTitle("X Mover")
	systray.SetTooltip("X Mover - 万能互传")
	systray.SetIcon(iconData)

	mOpen := systray.AddMenuItem("打开浏览器", "打开 X Mover 页面")
	systray.AddSeparator()
	mQuit := systray.AddMenuItem("退出", "退出 X Mover")

	go func() {
		for {
			select {
			case <-mOpen.ClickedCh:
				if t.OpenFn != nil {
					t.OpenFn(t.URL)
				}
			case <-mQuit.ClickedCh:
				if t.QuitFn != nil {
					t.QuitFn()
				}
				systray.Quit()
				return
			}
		}
	}()
}

func (t *TrayApp) onExit() {
	// cleanup if needed
}
