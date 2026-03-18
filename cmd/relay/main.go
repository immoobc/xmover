// Command relay is the X Mover relay server entry point.
// It starts a WebSocket relay that bridges connections between devices
// that are not on the same local network.
//
// On Windows, it runs as a GUI app with a system tray icon (no console window).
// On other platforms, it runs in the terminal.
//
// Usage:
//
//	xmover-relay [--addr :8080] [--max-age 30m] [--tls-cert cert.pem] [--tls-key key.pem]
package main

import (
	"crypto/tls"
	"flag"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/xmover/xmover/internal/relay"
	"github.com/xmover/xmover/web"
)

var httpServer *http.Server

func main() {
	addr := flag.String("addr", ":5005", "listen address (host:port)")
	maxAge := flag.Duration("max-age", 30*time.Minute, "maximum session age before expiry")
	tlsCert := flag.String("tls-cert", "", "path to TLS certificate file (PEM)")
	tlsKey := flag.String("tls-key", "", "path to TLS private key file (PEM)")
	flag.Parse()

	setupLogging()

	server := relay.NewRelayServer(*maxAge)
	server.StartCleanupLoop()
	defer server.StopCleanupLoop()

	// Build a combined handler: relay endpoints + embedded Web UI static files.
	relayHandler := server.Handler()
	staticFS, err := fs.Sub(web.StaticFiles, "static")
	if err != nil {
		log.Fatalf("failed to create sub filesystem: %v", err)
	}
	fileServer := http.FileServer(http.FS(staticFS))

	combinedMux := http.NewServeMux()
	combinedMux.Handle("/register", relayHandler)
	combinedMux.Handle("/session/", relayHandler)
	combinedMux.Handle("/health", relayHandler)
	combinedMux.Handle("/upload", relayHandler)
	combinedMux.Handle("/download/", relayHandler)
	combinedMux.Handle("/", fileServer)

	httpServer = &http.Server{
		Addr:              *addr,
		Handler:           combinedMux,
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      0,
		IdleTimeout:       60 * time.Second,
	}

	useTLS := *tlsCert != "" && *tlsKey != ""
	if useTLS {
		cert, err := tls.LoadX509KeyPair(*tlsCert, *tlsKey)
		if err != nil {
			log.Fatalf("failed to load TLS certificate: %v", err)
		}
		httpServer.TLSConfig = &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS12,
		}
	}

	// Graceful shutdown on SIGINT/SIGTERM.
	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		log.Printf("received signal, shutting down...")
		httpServer.Close()
	}()

	log.Printf("xmover-relay listening on %s", *addr)

	// Start HTTP server in background.
	go func() {
		var err error
		if useTLS {
			err = httpServer.ListenAndServeTLS("", "")
		} else {
			err = httpServer.ListenAndServe()
		}
		if err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
		// Server stopped — quit tray (on Windows) or exit.
		quitTray()
	}()

	// On Windows: show tray icon and block. On other platforms: block on signal.
	runTray()
}
