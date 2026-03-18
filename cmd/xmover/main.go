// Command xmover is the X Mover client entry point.
// It starts a local HTTP server serving the embedded Web UI and opens
// the user's default browser. All peer connections go through the relay server.
//
// On Windows, it runs as a GUI app with a system tray icon (no console window).
// On other platforms, it runs in the terminal with Enter-to-reopen-browser.
//
// Usage:
//
//	xmover [--mode disposable|permanent] [--port 8765] [--relay-url ws://...]
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/xmover/xmover/internal/config"
	"github.com/xmover/xmover/internal/install"
	"github.com/xmover/xmover/internal/tray"
	"github.com/xmover/xmover/internal/webui"
)

func main() {
	mode := flag.String("mode", "", "installation mode: disposable or permanent (prompted if omitted)")
	port := flag.Int("port", 0, "local HTTP server port (overrides config file)")
	relayURL := flag.String("relay-url", "", "relay server URL (overrides config file)")
	flag.Parse()

	// Log to file on Windows (no console).
	setupLogging()

	// Load YAML config (defaults if file not found).
	fileCfg, cfgPath, cfgErr := config.Load()
	if cfgErr != nil {
		log.Printf("config warning: %v (using defaults)", cfgErr)
	} else if cfgPath != "" {
		log.Printf("config loaded from: %s", cfgPath)
	}

	// CLI flags override config file values.
	if *port > 0 {
		fileCfg.Server.Port = *port
	}
	if *mode != "" {
		fileCfg.Mode = *mode
	}

	// Resolve installation mode.
	installMode, err := resolveMode(fileCfg.Mode)
	if err != nil {
		log.Fatalf("invalid mode: %v", err)
	}

	// Set up installation manager.
	mgr, err := install.NewManager(installMode)
	if err != nil {
		log.Fatalf("install setup failed: %v", err)
	}

	cfg := mgr.Config()
	log.Printf("mode: %s, base dir: %s", cfg.Mode, cfg.BaseDir)

	// Auto-detect relay server: CLI flag > config file > auto-detect.
	chosenRelay := *relayURL
	if chosenRelay == "" {
		chosenRelay = detectRelay(fileCfg.Relay.LocalURL, fileCfg.Relay.RemoteURL)
	}

	// For QR code: if relay is local, replace 127.0.0.1 with LAN IP
	// so the phone can reach it.
	actualRelayURL := resolveRelayURL(chosenRelay)
	log.Printf("relay: %s (QR code URL will use: %s)", chosenRelay, actualRelayURL)
	handler := webui.NewHandler(actualRelayURL)

	// Wire cleanup engine into handler for disposable mode.
	if installMode == install.DisposableMode && mgr.CleanupEngine() != nil {
		handler.SetCleanupEngine(mgr.CleanupEngine())
	}

	// Build HTTP server.
	addr := fmt.Sprintf(":%d", fileCfg.Server.Port)
	httpServer := &http.Server{
		Addr:              addr,
		Handler:           handler.ServeHTTP(),
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      0, // WebSocket needs no write timeout
		IdleTimeout:       120 * time.Second,
	}

	localURL := fmt.Sprintf("http://127.0.0.1:%d", fileCfg.Server.Port)

	// Graceful shutdown on SIGINT/SIGTERM.
	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		log.Printf("shutting down...")

		if installMode == install.DisposableMode {
			result, cleanErr := mgr.Cleanup()
			if cleanErr != nil {
				log.Printf("cleanup error: %v", cleanErr)
			} else {
				log.Printf("cleanup: %d files deleted, %d bytes freed", result.FilesDeleted, result.BytesFreed)
			}
		}

		httpServer.Close()
	}()

	// Open browser after server is ready.
	go func() {
		for i := 0; i < 20; i++ {
			conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", fileCfg.Server.Port), 200*time.Millisecond)
			if err == nil {
				conn.Close()
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		log.Printf("opening browser: %s", localURL)
		openBrowser(localURL)
	}()

	// System tray (Windows) or terminal prompt (other OS).
	trayApp := tray.NewTrayApp(
		localURL,
		func(u string) { openBrowser(u) },
		func() { httpServer.Close() },
	)

	// Start HTTP server in background.
	go func() {
		log.Printf("X Mover listening on %s", localURL)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
		// Server stopped, quit tray.
		trayApp.Quit()
	}()

	// On non-Windows, also print to terminal.
	if runtime.GOOS != "windows" {
		fmt.Printf("X Mover 已启动: %s\n", localURL)
		fmt.Println("按回车键重新打开浏览器，Ctrl+C 退出")
		go stdinReopenLoop(localURL)
	}

	// systray.Run blocks on the main goroutine (required on some platforms).
	// On non-Windows, tray.Run blocks forever (select{}).
	trayApp.Run()
}

func stdinReopenLoop(url string) {
	buf := make([]byte, 256)
	for {
		_, err := os.Stdin.Read(buf)
		if err != nil {
			return
		}
		fmt.Printf("正在打开浏览器: %s\n", url)
		openBrowser(url)
	}
}

func resolveMode(modeStr string) (install.Mode, error) {
	switch modeStr {
	case "", "disposable":
		return install.DisposableMode, nil
	case "permanent":
		return install.PermanentMode, nil
	default:
		return "", fmt.Errorf("unknown mode %q, use 'disposable' or 'permanent'", modeStr)
	}
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		log.Printf("failed to open browser: %v (please open %s manually)", err, url)
	}
}

// resolveRelayURL replaces 127.0.0.1 or localhost in the relay URL with the
// machine's LAN IP so that the QR code URL is reachable from the phone.
func resolveRelayURL(relayURL string) string {
	if !strings.Contains(relayURL, "127.0.0.1") && !strings.Contains(relayURL, "localhost") {
		return relayURL
	}
	lanIP := getLocalIP()
	if lanIP == "" {
		return relayURL
	}
	result := strings.Replace(relayURL, "127.0.0.1", lanIP, 1)
	result = strings.Replace(result, "localhost", lanIP, 1)
	return result
}

// getLocalIP returns the first non-loopback IPv4 address of the machine.
func getLocalIP() string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	for _, addr := range addrs {
		if ipNet, ok := addr.(*net.IPNet); ok && !ipNet.IP.IsLoopback() && ipNet.IP.To4() != nil {
			return ipNet.IP.String()
		}
	}
	return ""
}

// detectRelay tries the local relay first; if unreachable, falls back to remote.
func detectRelay(localRelayURL, remoteRelayURL string) string {
	// Extract host:port from the local relay URL for TCP probe.
	localAddr := extractHostPort(localRelayURL, "127.0.0.1:5005")
	conn, err := net.DialTimeout("tcp", localAddr, 1*time.Second)
	if err == nil {
		conn.Close()
		log.Printf("本地 relay 可用 (%s)", localRelayURL)
		return localRelayURL
	}
	log.Printf("本地 relay 不可用，使用远程 relay (%s)", remoteRelayURL)
	return remoteRelayURL
}

// extractHostPort extracts host:port from a WebSocket or HTTP URL.
func extractHostPort(rawURL, fallback string) string {
	u := rawURL
	for _, prefix := range []string{"wss://", "ws://", "https://", "http://"} {
		if strings.HasPrefix(strings.ToLower(u), prefix) {
			u = u[len(prefix):]
			break
		}
	}
	// Remove path
	if idx := strings.Index(u, "/"); idx >= 0 {
		u = u[:idx]
	}
	if u == "" {
		return fallback
	}
	// Add default port if missing
	if !strings.Contains(u, ":") {
		if strings.HasPrefix(strings.ToLower(rawURL), "wss://") || strings.HasPrefix(strings.ToLower(rawURL), "https://") {
			u += ":443"
		} else {
			u += ":80"
		}
	}
	return u
}
