// Package relay implements the xmover-relay server which bridges WebSocket
// connections between devices that are not on the same local network.
// Sessions are persistent — when one side disconnects, the session stays alive
// and allows reconnection with the same token.
package relay

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	DefaultMaxSessionAge = 30 * time.Minute
	CleanupInterval      = 1 * time.Minute
)

type RelaySession struct {
	Token     string
	CreatedAt time.Time
	LastUsed  time.Time
	mu        sync.Mutex

	conn1 *websocket.Conn
	conn2 *websocket.Conn

	// peerReady is closed when the second connection arrives, carrying the conn.
	// The waiting goroutine receives this signal and starts bridging.
	peerCh chan *websocket.Conn
}

type uploadedFile struct {
	data      []byte
	name      string
	mime      string
	createdAt time.Time
}

type RelayServer struct {
	sessions      map[string]*RelaySession
	uploads       map[string]*uploadedFile
	mu            sync.RWMutex
	maxSessionAge time.Duration
	stopCleanup   chan struct{}
	upgrader      websocket.Upgrader
}

func NewRelayServer(maxAge time.Duration) *RelayServer {
	if maxAge == 0 {
		maxAge = DefaultMaxSessionAge
	}
	return &RelayServer{
		sessions:      make(map[string]*RelaySession),
		uploads:       make(map[string]*uploadedFile),
		maxSessionAge: maxAge,
		stopCleanup:   make(chan struct{}),
		upgrader: websocket.Upgrader{
			ReadBufferSize:  1024 * 1024,
			WriteBufferSize: 1024 * 1024,
			CheckOrigin:     func(r *http.Request) bool { return true },
		},
	}
}

func (rs *RelayServer) RegisterSession(token string) error {
	if token == "" {
		return fmt.Errorf("empty session token")
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if s, exists := rs.sessions[token]; exists {
		s.mu.Lock()
		s.LastUsed = time.Now()
		s.mu.Unlock()
		return nil
	}
	rs.sessions[token] = &RelaySession{
		Token:     token,
		CreatedAt: time.Now(),
		LastUsed:  time.Now(),
	}
	return nil
}

func (rs *RelayServer) getOrCreateSession(token string) *RelaySession {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	s, exists := rs.sessions[token]
	if !exists {
		s = &RelaySession{
			Token:     token,
			CreatedAt: time.Now(),
			LastUsed:  time.Now(),
		}
		rs.sessions[token] = s
	}
	return s
}

// HandleConnection assigns a WebSocket to a session slot.
//
// Architecture:
//   - First connection: takes slot, blocks waiting for peer via channel.
//     No goroutines read from the connection while waiting.
//   - Second connection: sends itself to the waiting goroutine via channel,
//     then runs one direction of the bridge (conn2→conn1).
//     The first goroutine runs the other direction (conn1→conn2).
//   - This ensures exactly ONE goroutine reads from each connection at any time.
func (rs *RelayServer) HandleConnection(token string, conn *websocket.Conn) error {
	if token == "" {
		return fmt.Errorf("empty session token")
	}

	session := rs.getOrCreateSession(token)

	session.mu.Lock()
	session.LastUsed = time.Now()

	if session.conn1 == nil {
		// First connection — take slot 1 and wait for peer
		session.conn1 = conn
		ch := make(chan *websocket.Conn, 1)
		session.peerCh = ch
		session.mu.Unlock()

		log.Printf("[relay] session %s: slot 1 connected, waiting for peer...", token)
		return rs.waitAndBridge(session, conn, ch, 1)
	}

	if session.conn2 == nil {
		// Second connection — take slot 2 and notify the waiter
		session.conn2 = conn
		ch := session.peerCh
		session.peerCh = nil
		session.mu.Unlock()

		log.Printf("[relay] session %s: slot 2 connected, starting bridge", token)

		// Send ourselves to the waiting goroutine
		if ch != nil {
			ch <- conn
		} else {
			// No waiter (slot 1 already disconnected) — we become the waiter
			session.mu.Lock()
			newCh := make(chan *websocket.Conn, 1)
			session.peerCh = newCh
			session.mu.Unlock()
			return rs.waitAndBridge(session, conn, newCh, 2)
		}

		// Run conn2 → conn1 direction. The waiter runs conn1 → conn2.
		session.mu.Lock()
		c1 := session.conn1
		session.mu.Unlock()

		forward(conn, c1) // blocks until conn or c1 dies

		// Bridge ended from our side — close both
		conn.Close()
		if c1 != nil {
			c1.Close()
		}

		session.mu.Lock()
		if session.conn2 == conn {
			session.conn2 = nil
		}
		session.mu.Unlock()

		log.Printf("[relay] session %s: slot 2 bridge direction ended", token)
		return nil
	}

	// Both slots occupied — close old conn1 and replace
	old := session.conn1
	session.conn1 = conn
	ch := make(chan *websocket.Conn, 1)
	session.peerCh = ch
	// Also close conn2 to break any existing bridge
	old2 := session.conn2
	session.conn2 = nil
	session.mu.Unlock()

	if old != nil {
		old.Close()
	}
	if old2 != nil {
		old2.Close()
	}

	log.Printf("[relay] session %s: replaced slot 1, waiting for peer...", token)
	return rs.waitAndBridge(session, conn, ch, 1)
}

// waitAndBridge blocks until a peer arrives via ch, then runs one direction
// of the bridge (myConn → peer). Returns when the bridge ends.
func (rs *RelayServer) waitAndBridge(session *RelaySession, myConn *websocket.Conn, ch chan *websocket.Conn, slot int) error {
	// We do NOT read from myConn while waiting — no goroutines touch it.
	// We just block on the channel. If myConn dies, the peer's HandleConnection
	// will find the slot empty and become the new waiter.
	//
	// To detect myConn death without reading, we use a ping ticker.
	stopPing := make(chan struct{})
	connDead := make(chan struct{}, 1)
	go func() {
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				err := myConn.WriteControl(
					websocket.PingMessage, nil,
					time.Now().Add(10*time.Second),
				)
				if err != nil {
					select {
					case connDead <- struct{}{}:
					default:
					}
					return
				}
			case <-stopPing:
				return
			}
		}
	}()

	select {
	case peer := <-ch:
		close(stopPing)
		if peer == nil {
			return nil // channel closed, session being cleaned up
		}

		log.Printf("[relay] session %s: bridge starting (slot %d got peer)", session.Token, slot)

		// Clear any deadlines
		myConn.SetReadDeadline(time.Time{})
		peer.SetReadDeadline(time.Time{})

		// I run myConn → peer. The peer's goroutine runs peer → myConn.
		forward(myConn, peer)

		// My direction ended — close both to unblock the other direction
		myConn.Close()
		peer.Close()

		session.mu.Lock()
		if slot == 1 && session.conn1 == myConn {
			session.conn1 = nil
		} else if slot == 2 && session.conn2 == myConn {
			session.conn2 = nil
		}
		session.mu.Unlock()

		log.Printf("[relay] session %s: slot %d bridge direction ended", session.Token, slot)
		return nil

	case <-connDead:
		close(stopPing)
		session.mu.Lock()
		if slot == 1 && session.conn1 == myConn {
			session.conn1 = nil
		} else if slot == 2 && session.conn2 == myConn {
			session.conn2 = nil
		}
		if session.peerCh == ch {
			session.peerCh = nil
		}
		session.mu.Unlock()
		myConn.Close()
		log.Printf("[relay] session %s: slot %d died while waiting", session.Token, slot)
		return nil
	}
}

func forward(src, dst *websocket.Conn) {
	for {
		msgType, data, err := src.ReadMessage()
		if err != nil {
			return
		}
		if err := dst.WriteMessage(msgType, data); err != nil {
			return
		}
	}
}

func (rs *RelayServer) CleanExpiredSessions(maxAge time.Duration) {
	rs.mu.Lock()
	defer rs.mu.Unlock()

	now := time.Now()
	for token, session := range rs.sessions {
		session.mu.Lock()
		idle := now.Sub(session.LastUsed)
		session.mu.Unlock()

		if idle > maxAge {
			session.mu.Lock()
			if session.conn1 != nil {
				session.conn1.Close()
			}
			if session.conn2 != nil {
				session.conn2.Close()
			}
			if session.peerCh != nil {
				close(session.peerCh)
				session.peerCh = nil
			}
			session.mu.Unlock()
			delete(rs.sessions, token)
			log.Printf("cleaned expired session: %s (idle: %v)", token, idle)
		}
	}
	for id, uf := range rs.uploads {
		if now.Sub(uf.createdAt) > maxAge {
			delete(rs.uploads, id)
			log.Printf("cleaned expired upload: %s", id)
		}
	}
}

func (rs *RelayServer) StartCleanupLoop() {
	go func() {
		ticker := time.NewTicker(CleanupInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				rs.CleanExpiredSessions(rs.maxSessionAge)
			case <-rs.stopCleanup:
				return
			}
		}
	}()
}

func (rs *RelayServer) StopCleanupLoop() {
	select {
	case rs.stopCleanup <- struct{}{}:
	default:
	}
}

func (rs *RelayServer) SessionCount() int {
	rs.mu.RLock()
	defer rs.mu.RUnlock()
	return len(rs.sessions)
}

func (rs *RelayServer) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/register", rs.handleRegister)
	mux.HandleFunc("/session/", rs.handleSession)
	mux.HandleFunc("/health", rs.handleHealth)
	mux.HandleFunc("/upload", rs.handleUpload)
	mux.HandleFunc("/download/", rs.handleDownload)
	return mux
}

func (rs *RelayServer) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	token := r.URL.Query().Get("token")
	if token == "" {
		http.Error(w, "missing token parameter", http.StatusBadRequest)
		return
	}
	if err := rs.RegisterSession(token); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.WriteHeader(http.StatusCreated)
	fmt.Fprintf(w, `{"status":"registered","token":"%s"}`, token)
}

func (rs *RelayServer) handleSession(w http.ResponseWriter, r *http.Request) {
	token := extractToken(r.URL.Path)
	if token == "" {
		http.Error(w, "missing session token in path", http.StatusBadRequest)
		return
	}
	conn, err := rs.upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("websocket upgrade failed: %v", err)
		return
	}
	if err := rs.HandleConnection(token, conn); err != nil {
		log.Printf("handle connection error for token %s: %v", token, err)
		conn.Close()
	}
}

func (rs *RelayServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"status":"ok","sessions":%d}`, rs.SessionCount())
}

func (rs *RelayServer) handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 200*1024*1024)
	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "failed to read file: "+err.Error(), http.StatusBadRequest)
		return
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		http.Error(w, "failed to read file data", http.StatusInternalServerError)
		return
	}

	id := generateFileID()
	mime := header.Header.Get("Content-Type")
	if mime == "" {
		mime = "application/octet-stream"
	}

	rs.mu.Lock()
	rs.uploads[id] = &uploadedFile{
		data:      data,
		name:      header.Filename,
		mime:      mime,
		createdAt: time.Now(),
	}
	rs.mu.Unlock()

	log.Printf("file uploaded: %s (%s, %d bytes)", header.Filename, id, len(data))
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"id":"%s","name":"%s","size":%d}`, id, header.Filename, len(data))
}

func (rs *RelayServer) handleDownload(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/download/")
	parts := strings.SplitN(path, "/", 2)
	if len(parts) == 0 || parts[0] == "" {
		http.Error(w, "missing file ID", http.StatusBadRequest)
		return
	}
	id := parts[0]

	rs.mu.RLock()
	uf, exists := rs.uploads[id]
	rs.mu.RUnlock()

	if !exists {
		http.Error(w, "file not found or expired", http.StatusNotFound)
		return
	}

	filename := uf.name
	if len(parts) > 1 && parts[1] != "" {
		filename = parts[1]
	}

	w.Header().Set("Content-Type", uf.mime)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(uf.data)))
	w.Write(uf.data)
}

func generateFileID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func extractToken(path string) string {
	const prefix = "/session/"
	if len(path) <= len(prefix) {
		return ""
	}
	return path[len(prefix):]
}
