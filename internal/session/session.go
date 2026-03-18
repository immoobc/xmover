// Package session implements the SessionManager which handles device pairing
// and session lifecycle management for X Mover.
package session

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/xmover/xmover/internal/models"
)

// buildJoinURL converts a relay WebSocket URL to an HTTP URL with a join query param.
// e.g. ws://127.0.0.1:5005 → http://127.0.0.1:5005/?join=<token>
func buildJoinURL(relayURL, token string) string {
	lower := strings.ToLower(relayURL)
	var httpURL string
	switch {
	case strings.HasPrefix(lower, "wss://"):
		httpURL = "https://" + relayURL[6:]
	case strings.HasPrefix(lower, "ws://"):
		httpURL = "http://" + relayURL[5:]
	case strings.HasPrefix(lower, "https://"), strings.HasPrefix(lower, "http://"):
		httpURL = relayURL
	default:
		httpURL = "http://" + relayURL
	}
	httpURL = strings.TrimRight(httpURL, "/")
	return fmt.Sprintf("%s/?join=%s", httpURL, token)
}

// SessionManager manages device pairing and session lifecycle.
// It enforces the invariant that at most one session is active at any time.
type SessionManager struct {
	activeSession *models.Session
	mu            sync.Mutex
}

// NewSessionManager creates a new SessionManager with no active session.
func NewSessionManager() *SessionManager {
	return &SessionManager{}
}

// CreateSession generates a new session and returns session info including
// QR code data for pairing. If a session is already active, it is closed first.
// All connections go through the relay server.
func (sm *SessionManager) CreateSession(relayURL string) (*models.SessionInfo, error) {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	// Enforce uniqueness: close any existing session.
	sm.closeActiveLocked()

	token, err := generateToken()
	if err != nil {
		return nil, fmt.Errorf("generate token: %w", err)
	}

	sessionID, err := generateToken()
	if err != nil {
		return nil, fmt.Errorf("generate session id: %w", err)
	}

	// Build QR code data as a URL that the phone can open directly.
	// The relay server serves the Web UI, so the phone scans → opens browser → auto-joins.
	qrURL := buildJoinURL(relayURL, token)

	// Create the new session.
	sm.activeSession = &models.Session{
		SessionID: sessionID,
		Token:     token,
		Status:    "connecting",
		CreatedAt: time.Now(),
	}

	info := &models.SessionInfo{
		SessionID:  sessionID,
		Token:      token,
		RelayURL:   relayURL,
		QRCodeData: qrURL,
	}

	return info, nil
}

// JoinSession connects to an existing session using QR code data.
// The qrData can be either a URL (http://host/#join=token) or legacy JSON.
// If a session is already active, it is closed first.
func (sm *SessionManager) JoinSession(qrData string) (*models.Session, error) {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	// Enforce uniqueness: close any existing session.
	sm.closeActiveLocked()

	// Try to extract token from URL format first: http://host/#join=<token>
	token := extractTokenFromURL(qrData)

	// Fallback: try JSON format for backward compatibility
	if token == "" {
		var qr models.QRCodeData
		if err := json.Unmarshal([]byte(qrData), &qr); err == nil && qr.Token != "" {
			token = qr.Token
		}
	}

	if token == "" {
		return nil, fmt.Errorf("无法从二维码数据中提取会话令牌")
	}

	sessionID, err := generateToken()
	if err != nil {
		return nil, fmt.Errorf("generate session id: %w", err)
	}

	session := &models.Session{
		SessionID: sessionID,
		Token:     token,
		Status:    "connecting",
		CreatedAt: time.Now(),
	}

	sm.activeSession = session
	return session, nil
}

// extractTokenFromURL extracts the join token from a URL like http://host/?join=<token>
func extractTokenFromURL(data string) string {
	// Try query param format: ?join=<token>
	if idx := strings.Index(data, "?join="); idx >= 0 {
		token := data[idx+6:]
		// Remove any trailing hash or query params
		if hashIdx := strings.IndexAny(token, "#&"); hashIdx >= 0 {
			token = token[:hashIdx]
		}
		return token
	}
	// Fallback: hash format #join=<token>
	if idx := strings.Index(data, "#join="); idx >= 0 {
		return data[idx+6:]
	}
	return ""
}

// GetActiveSession returns the current active session, or nil if none.
func (sm *SessionManager) GetActiveSession() *models.Session {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	return sm.activeSession
}

// CloseSession terminates the active session. Returns nil if no session is active.
func (sm *SessionManager) CloseSession() error {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	sm.closeActiveLocked()
	return nil
}

// closeActiveLocked marks the current session as disconnected and clears it.
// Must be called with sm.mu held.
func (sm *SessionManager) closeActiveLocked() {
	if sm.activeSession != nil {
		sm.activeSession.Status = "disconnected"
		sm.activeSession = nil
	}
}

// generateToken produces a 16-byte random hex token.
func generateToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
