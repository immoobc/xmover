//go:build windows

package main

import (
	"log"
	"os"
	"path/filepath"

	"fyne.io/systray"
)

func setupLogging() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	logPath := filepath.Join(filepath.Dir(exe), "relay.log")
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return
	}
	log.SetOutput(f)
}

func runTray() {
	systray.Run(onReady, onExit)
}

func quitTray() {
	systray.Quit()
}

func onReady() {
	systray.SetTitle("X Mover Relay")
	systray.SetTooltip("X Mover Relay Server")
	systray.SetIcon(relayIconData)

	mQuit := systray.AddMenuItem("退出", "退出 Relay 服务")

	go func() {
		<-mQuit.ClickedCh
		log.Printf("user requested quit from tray")
		if httpServer != nil {
			httpServer.Close()
		}
		systray.Quit()
	}()
}

func onExit() {}
