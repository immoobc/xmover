// Package webui implements the HTTP and WebSocket handler that bridges
// the embedded Web UI with the Go backend for X Mover.
// All peer connections go through the relay server.
// Sessions use a stable token — the QR code stays the same across reconnections.
package webui

import (
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/skip2/go-qrcode"
	"github.com/xmover/xmover/internal/cleanup"
	"github.com/xmover/xmover/internal/models"
	"github.com/xmover/xmover/internal/network"
	"github.com/xmover/xmover/internal/session"
	"github.com/xmover/xmover/web"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024 * 1024,
	WriteBufferSize: 1024 * 1024,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

// UIMessage represents a message exchanged between the Web UI and Go backend.
type UIMessage struct {
	Type        string               `json:"type"`
	Mode        string               `json:"mode,omitempty"`
	QRData      string               `json:"qrData,omitempty"`
	QRImage     string               `json:"qrImage,omitempty"` // base64 PNG data URL
	Name        string               `json:"name,omitempty"`
	Size        int64                `json:"size,omitempty"`
	MimeType    string               `json:"mimeType,omitempty"`
	Data        string               `json:"data,omitempty"`
	Text        string               `json:"text,omitempty"`
	Message     string               `json:"message,omitempty"`
	State       string               `json:"state,omitempty"`
	TransferID  string               `json:"transferId,omitempty"`
	ItemID      string               `json:"itemId,omitempty"`
	ItemName    string               `json:"itemName,omitempty"`
	Progress    float64              `json:"progress,omitempty"`
	Status      string               `json:"status,omitempty"`
	Item        *models.TransferItem `json:"item,omitempty"`
	TotalChunks int                  `json:"totalChunks,omitempty"`
	ChunkIndex  int                  `json:"chunkIndex,omitempty"`
}

// Handler manages the Web UI HTTP server and WebSocket connections.
type Handler struct {
	sessionMgr  *session.SessionManager
	relayURL    string
	installMode string
	cleanupEng  *cleanup.CleanupEngine
	mu          sync.Mutex

	// peerConn is the WebSocket connection to the paired device (via relay).
	peerConn *websocket.Conn
	peerMu   sync.Mutex // protects writes to peerConn
	// uiConn is the WebSocket connection to the local browser UI.
	uiConn *websocket.Conn
	uiMu   sync.Mutex

	// stableToken is generated once at startup and reused for all sessions.
	stableToken   string
	stableQRData  string
	stableQRImage string
	peerConnected bool

	currentToken string

	streamItems   map[string]*streamItem
	streamItemsMu sync.Mutex

	// stopRelay signals the relay listener goroutine to stop.
	stopRelay chan struct{}
	// relayRunning prevents multiple relay loops from starting.
	relayRunning bool
}

// NewHandler creates a new Web UI handler.
func NewHandler(relayURL string) *Handler {
	token := generateID()
	h := &Handler{
		sessionMgr:  session.NewSessionManager(),
		relayURL:    relayURL,
		stableToken: token,
		streamItems: make(map[string]*streamItem),
		stopRelay:   make(chan struct{}),
	}
	// Pre-generate QR code data
	h.stableQRData = h.buildJoinURL(token)
	qrPNG, err := qrcode.Encode(h.stableQRData, qrcode.Medium, 256)
	if err == nil {
		h.stableQRImage = "data:image/png;base64," + base64.StdEncoding.EncodeToString(qrPNG)
	} else {
		log.Printf("QR code generation failed: %v", err)
	}
	return h
}

// buildJoinURL builds the URL that the phone opens after scanning the QR code.
func (h *Handler) buildJoinURL(token string) string {
	relayURL := h.relayURL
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

// SetCleanupEngine sets the cleanup engine for disposable mode cleanup on session end.
func (h *Handler) SetCleanupEngine(ce *cleanup.CleanupEngine) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.cleanupEng = ce
}

// ServeHTTP returns an http.Handler that serves the Web UI and WebSocket endpoint.
func (h *Handler) ServeHTTP() http.Handler {
	mux := http.NewServeMux()

	// Serve embedded static files.
	staticFS, err := fs.Sub(web.StaticFiles, "static")
	if err != nil {
		log.Fatalf("failed to create sub filesystem: %v", err)
	}
	fileServer := http.FileServer(http.FS(staticFS))
	mux.Handle("/", fileServer)

	// WebSocket endpoint for UI communication.
	mux.HandleFunc("/ws", h.handleWebSocket)

	return mux
}

// handleWebSocket upgrades the HTTP connection to WebSocket and handles
// bidirectional communication with the Web UI.
func (h *Handler) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("websocket upgrade failed: %v", err)
		return
	}
	defer conn.Close()

	h.uiMu.Lock()
	h.uiConn = conn
	h.uiMu.Unlock()

	// If we already have a peer connection, notify the UI immediately
	h.mu.Lock()
	hasPeer := h.peerConn != nil && h.peerConnected
	h.mu.Unlock()
	if hasPeer {
		h.sendToUI(&UIMessage{Type: "peer_connected", State: "connected"})
	}

	for {
		_, msgBytes, err := conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseNormalClosure) {
				log.Printf("websocket read error: %v", err)
			}
			break
		}

		var msg UIMessage
		if err := json.Unmarshal(msgBytes, &msg); err != nil {
			h.sendToUI(&UIMessage{Type: "error", Message: "invalid message format"})
			continue
		}

		h.handleUIMessage(&msg)
	}
}

// handleUIMessage processes a message from the Web UI.
func (h *Handler) handleUIMessage(msg *UIMessage) {
	switch msg.Type {
	case "set_mode":
		h.handleSetMode(msg)
	case "create_session":
		h.handleCreateSession()
	case "join_session":
		h.handleJoinSession(msg)
	case "send_file":
		h.handleSendFile(msg)
	case "send_file_meta":
		h.handleSendFileMeta(msg)
	case "send_file_chunk":
		h.handleSendFileChunk(msg)
	case "send_file_end":
		h.handleSendFileEnd(msg)
	case "send_text":
		h.handleSendText(msg)
	case "close_session":
		h.handleCloseSession()
	default:
		h.sendToUI(&UIMessage{Type: "error", Message: "unknown message type: " + msg.Type})
	}
}

func (h *Handler) handleSetMode(msg *UIMessage) {
	h.mu.Lock()
	h.installMode = msg.Mode
	h.mu.Unlock()
	h.sendToUI(&UIMessage{Type: "status", State: "connected", Text: "模式已设置: " + msg.Mode})
}

func (h *Handler) handleCreateSession() {
	h.mu.Lock()
	h.currentToken = h.stableToken
	alreadyRunning := h.relayRunning
	h.mu.Unlock()

	// Only start one relay loop — subsequent create_session calls just re-send the QR
	if !alreadyRunning {
		go h.registerAndListenRelay(h.stableToken)
	}

	// Send the pre-generated stable QR code
	h.sendToUI(&UIMessage{
		Type:    "session_created",
		QRData:  h.stableQRData,
		QRImage: h.stableQRImage,
	})

	// If peer is already connected, notify UI immediately
	h.mu.Lock()
	hasPeer := h.peerConnected
	h.mu.Unlock()
	if hasPeer {
		h.sendToUI(&UIMessage{Type: "peer_connected", State: "connected"})
	}
}

// registerAndListenRelay registers the session token with the relay server
// and connects to wait for the peer. On disconnect, it auto-reconnects.
func (h *Handler) registerAndListenRelay(token string) {
	h.mu.Lock()
	if h.relayRunning {
		h.mu.Unlock()
		return
	}
	h.relayRunning = true
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		h.relayRunning = false
		h.mu.Unlock()
	}()

	relayHTTP := network.RelayToHTTP(h.relayURL)
	registerURL := fmt.Sprintf("%s/register?token=%s", relayHTTP, token)

	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: true,
				MinVersion:         tls.VersionTLS12,
			},
		},
	}

	resp, err := client.Post(registerURL, "application/json", nil)
	if err != nil {
		log.Printf("relay registration failed: %v", err)
		return
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		log.Printf("relay registration returned status %d", resp.StatusCode)
		return
	}

	log.Printf("session registered with relay server (token: %s...)", token[:8])

	// Connect to relay — auto-reconnect loop
	h.connectRelayLoop(token)
}

// connectRelayLoop connects to the relay and auto-reconnects on disconnect.
func (h *Handler) connectRelayLoop(token string) {
	backoff := time.Second

	for {
		select {
		case <-h.stopRelay:
			return
		default:
		}

		relayWSURL := network.BuildRelayWSURL(h.relayURL, token)
		dialer := &websocket.Dialer{
			HandshakeTimeout: 30 * time.Second,
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: true,
				MinVersion:         tls.VersionTLS12,
			},
		}

		conn, _, err := dialer.Dial(relayWSURL, nil)
		if err != nil {
			log.Printf("relay connection failed: %v, retrying in %v", err, backoff)
			select {
			case <-time.After(backoff):
			case <-h.stopRelay:
				return
			}
			if backoff < 30*time.Second {
				backoff *= 2
			}
			continue
		}

		backoff = time.Second // reset on successful connect
		log.Printf("connected to relay, waiting for peer...")

		h.mu.Lock()
		if h.peerConn != nil {
			h.peerConn.Close()
		}
		h.peerConn = conn
		h.mu.Unlock()

		// Block until this connection ends
		h.waitForPeerAndForward(conn)

		log.Printf("relay connection ended, reconnecting...")

		// Notify UI that peer disconnected (they can reconnect)
		h.mu.Lock()
		if h.peerConn == conn {
			h.peerConn = nil
			h.peerConnected = false
		}
		h.mu.Unlock()

		// 清理进行中的流式发送，并通知前端每个中断的传输
		h.streamItemsMu.Lock()
		for id, si := range h.streamItems {
			h.sendToUI(&UIMessage{
				Type:     "transfer_progress",
				ItemID:   si.itemID,
				ItemName: si.name,
				Progress: 0,
				Status:   "failed",
			})
			delete(h.streamItems, id)
		}
		h.streamItemsMu.Unlock()

		h.sendToUI(&UIMessage{
			Type:  "status",
			State: "reconnecting",
			Text:  "连接断开，等待重新连接...",
		})

		// Brief pause before reconnecting
		select {
		case <-time.After(time.Second):
		case <-h.stopRelay:
			return
		}
	}
}

func (h *Handler) handleJoinSession(msg *UIMessage) {
	_, err := h.sessionMgr.JoinSession(msg.QRData)
	if err != nil {
		h.sendToUI(&UIMessage{Type: "error", Message: "加入会话失败: " + err.Error()})
		return
	}

	h.sendToUI(&UIMessage{Type: "session_joined"})

	// Connect to the peer via relay.
	go h.connectToPeerRelay(msg.QRData)
}

// connectToPeerRelay connects to the relay server to reach the peer.
func (h *Handler) connectToPeerRelay(qrData string) {
	var token, relayURL string

	if idx := strings.Index(qrData, "?join="); idx >= 0 {
		token = qrData[idx+6:]
		if hashIdx := strings.IndexAny(token, "#&"); hashIdx >= 0 {
			token = token[:hashIdx]
		}
		urlPart := qrData[:idx]
		urlPart = strings.TrimRight(urlPart, "/")
		if strings.HasPrefix(urlPart, "https://") {
			relayURL = "wss://" + urlPart[8:]
		} else if strings.HasPrefix(urlPart, "http://") {
			relayURL = "ws://" + urlPart[7:]
		} else {
			relayURL = "ws://" + urlPart
		}
	} else if idx := strings.Index(qrData, "#join="); idx >= 0 {
		token = qrData[idx+6:]
		urlPart := qrData[:idx]
		urlPart = strings.TrimRight(urlPart, "/")
		if strings.HasPrefix(urlPart, "https://") {
			relayURL = "wss://" + urlPart[8:]
		} else if strings.HasPrefix(urlPart, "http://") {
			relayURL = "ws://" + urlPart[7:]
		} else {
			relayURL = "ws://" + urlPart
		}
	} else {
		var qr models.QRCodeData
		if err := json.Unmarshal([]byte(qrData), &qr); err != nil {
			h.sendToUI(&UIMessage{Type: "error", Message: "QR 数据解析失败"})
			return
		}
		token = qr.Token
		relayURL = qr.RelayURL
	}

	if token == "" {
		h.sendToUI(&UIMessage{Type: "error", Message: "无法提取会话令牌"})
		return
	}
	if relayURL == "" {
		h.sendToUI(&UIMessage{Type: "error", Message: "缺少 Relay 服务器地址"})
		return
	}

	relayWSURL := network.BuildRelayWSURL(relayURL, token)

	dialer := &websocket.Dialer{
		HandshakeTimeout: 30 * time.Second,
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true,
			MinVersion:         tls.VersionTLS12,
		},
	}

	conn, _, err := dialer.Dial(relayWSURL, nil)
	if err != nil {
		h.sendToUI(&UIMessage{Type: "error", Message: "连接失败: " + err.Error()})
		return
	}

	log.Printf("connected to peer via relay")
	h.setPeerConn(conn)
}

// handleCloseSession closes the current session and performs cleanup if needed.
func (h *Handler) handleCloseSession() {
	h.mu.Lock()
	peer := h.peerConn
	h.peerConn = nil
	ce := h.cleanupEng
	mode := h.installMode
	h.peerConnected = false
	h.mu.Unlock()

	// Stop the relay reconnect loop
	select {
	case h.stopRelay <- struct{}{}:
	default:
	}
	// Create a new stop channel for next session
	h.mu.Lock()
	h.stopRelay = make(chan struct{})
	h.mu.Unlock()

	if peer != nil {
		peer.Close()
	}

	if err := h.sessionMgr.CloseSession(); err != nil {
		log.Printf("close session error: %v", err)
	}

	if mode == "disposable" && ce != nil {
		result, err := ce.PerformCleanup()
		if err != nil {
			log.Printf("cleanup error: %v", err)
		} else {
			log.Printf("cleanup: %d files deleted, %d bytes freed", result.FilesDeleted, result.BytesFreed)
		}
	}

	h.sendToUI(&UIMessage{
		Type:  "status",
		State: "disconnected",
		Text:  "会话已关闭",
	})
}

// sendToUI sends a message to the connected Web UI.
func (h *Handler) sendToUI(msg *UIMessage) {
	h.uiMu.Lock()
	defer h.uiMu.Unlock()

	if h.uiConn == nil {
		return
	}

	data, err := json.Marshal(msg)
	if err != nil {
		log.Printf("failed to marshal UI message: %v", err)
		return
	}

	if err := h.uiConn.WriteMessage(websocket.TextMessage, data); err != nil {
		log.Printf("failed to send UI message: %v", err)
	}
}

// writeToPeer safely writes a message to the peer WebSocket connection.
func (h *Handler) writeToPeer(conn *websocket.Conn, msgType int, data []byte) error {
	h.peerMu.Lock()
	defer h.peerMu.Unlock()
	return conn.WriteMessage(msgType, data)
}

// setPeerConn sets the WebSocket connection to the paired device (via relay).
func (h *Handler) setPeerConn(conn *websocket.Conn) {
	h.mu.Lock()
	if h.peerConn != nil {
		h.peerConn.Close()
	}
	h.peerConn = conn
	h.peerConnected = true
	h.mu.Unlock()

	h.sendToUI(&UIMessage{
		Type:  "peer_connected",
		State: "connected",
	})

	// Start forwarding incoming data from peer to UI.
	go h.forwardPeerToUI(conn)
}

// generateID produces a random hex ID using crypto/rand.
func generateID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}
