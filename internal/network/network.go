// Package network provides relay WebSocket connection utilities for X Mover.
// All connections go through the relay server — no LAN direct connection logic.
package network

import (
	"crypto/tls"
	"fmt"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

const (
	// ConnectTimeout is the maximum time to wait for a WebSocket handshake.
	ConnectTimeout = 10 * time.Second
)

// NetworkLayer manages relay connections for X Mover.
type NetworkLayer struct {
	// TLSConfig allows overriding TLS settings (useful for testing).
	TLSConfig *tls.Config
}

// NewNetworkLayer creates a new NetworkLayer with default settings.
func NewNetworkLayer() *NetworkLayer {
	return &NetworkLayer{}
}

// ConnectRelay establishes a WebSocket connection through the relay server.
func (nl *NetworkLayer) ConnectRelay(relayURL, token string) (*websocket.Conn, error) {
	url := BuildRelayWSURL(relayURL, token)

	tlsCfg := nl.TLSConfig
	if tlsCfg == nil {
		tlsCfg = &tls.Config{
			MinVersion: tls.VersionTLS12,
		}
	}

	dialer := &websocket.Dialer{
		HandshakeTimeout: ConnectTimeout,
		TLSClientConfig:  tlsCfg,
	}

	conn, _, err := dialer.Dial(url, nil)
	if err != nil {
		return nil, fmt.Errorf("relay websocket dial: %w", err)
	}
	return conn, nil
}

// BuildRelayWSURL constructs a WebSocket URL for a relay connection.
func BuildRelayWSURL(relayURL, token string) string {
	url := EnsureWSScheme(relayURL)
	url = strings.TrimRight(url, "/")
	return fmt.Sprintf("%s/session/%s", url, token)
}

// EnsureWSScheme ensures a URL uses a WebSocket scheme (ws:// or wss://).
// It preserves the original security level: ws stays ws, wss stays wss.
func EnsureWSScheme(url string) string {
	lower := strings.ToLower(url)
	switch {
	case strings.HasPrefix(lower, "wss://"), strings.HasPrefix(lower, "ws://"):
		return url
	case strings.HasPrefix(lower, "https://"):
		return "wss://" + url[8:]
	case strings.HasPrefix(lower, "http://"):
		return "ws://" + url[7:]
	default:
		return "ws://" + url
	}
}

// RelayToHTTP converts a relay WebSocket URL to an HTTP URL for REST API calls.
func RelayToHTTP(relayURL string) string {
	lower := strings.ToLower(relayURL)
	switch {
	case strings.HasPrefix(lower, "wss://"):
		return "https://" + relayURL[6:]
	case strings.HasPrefix(lower, "ws://"):
		return "http://" + relayURL[5:]
	case strings.HasPrefix(lower, "https://"):
		return relayURL
	case strings.HasPrefix(lower, "http://"):
		return relayURL
	default:
		return "https://" + relayURL
	}
}
