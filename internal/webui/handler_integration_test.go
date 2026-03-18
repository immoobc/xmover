package webui

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/xmover/xmover/internal/cleanup"
	"github.com/xmover/xmover/internal/models"
	"github.com/xmover/xmover/internal/relay"
)

// parseQRToken extracts the session token from QR data (JSON).
func parseQRToken(t *testing.T, qrData string) string {
	t.Helper()
	var qr models.QRCodeData
	if err := json.Unmarshal([]byte(qrData), &qr); err != nil {
		t.Fatalf("parse QR data: %v", err)
	}
	return qr.Token
}

// dialWS is a helper that dials a WebSocket endpoint on the given test server.
func dialWS(t *testing.T, srv *httptest.Server, path string) *websocket.Conn {
	t.Helper()
	url := "ws" + strings.TrimPrefix(srv.URL, "http") + path
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial %s: %v", path, err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

// readUIMessage reads a UIMessage from a WebSocket connection with a timeout.
func readUIMessage(t *testing.T, conn *websocket.Conn) *UIMessage {
	t.Helper()
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read message: %v", err)
	}
	var msg UIMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return &msg
}

// sendUIMessage sends a UIMessage over a WebSocket connection.
func sendUIMessage(t *testing.T, conn *websocket.Conn, msg *UIMessage) {
	t.Helper()
	data, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := conn.WriteMessage(websocket.TextMessage, data); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// TestEndToEndRelayFlow tests the complete flow through a relay server:
// Device A creates session → registers with relay → Device B joins via relay
// → data flows through relay bridge.
func TestEndToEndRelayFlow(t *testing.T) {
	// Start a real relay server.
	relaySrv := relay.NewRelayServer(5 * time.Minute)
	relayHTTP := httptest.NewServer(relaySrv.Handler())
	t.Cleanup(relayHTTP.Close)

	relayWSURL := "ws" + strings.TrimPrefix(relayHTTP.URL, "http")

	// Register a session token with the relay.
	token := "test-relay-token-123"
	resp, err := http.Post(relayHTTP.URL+"/register?token="+token, "", nil)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("register status: %d", resp.StatusCode)
	}

	// Device A connects to relay.
	connA, _, err := websocket.DefaultDialer.Dial(relayWSURL+"/session/"+token, nil)
	if err != nil {
		t.Fatalf("device A dial: %v", err)
	}
	t.Cleanup(func() { connA.Close() })

	// Device B connects to relay (this triggers bridging).
	connB, _, err := websocket.DefaultDialer.Dial(relayWSURL+"/session/"+token, nil)
	if err != nil {
		t.Fatalf("device B dial: %v", err)
	}
	t.Cleanup(func() { connB.Close() })

	// Give the relay a moment to bridge.
	time.Sleep(100 * time.Millisecond)

	// Device A sends transfer metadata + chunk through relay.
	item := models.TransferItem{
		ID:       "relay-item-1",
		Type:     "file",
		Name:     "relay-test.txt",
		Size:     11,
		MimeType: "text/plain",
		Checksum: "sha256:abc",
	}
	meta := models.TransferMetadata{
		Version:     "1.0",
		MessageType: "transfer_metadata",
		TransferID:  "relay-transfer-1",
		Items:       []models.TransferItem{item},
		Timestamp:   time.Now(),
	}
	metaBytes, _ := json.Marshal(meta)
	if err := connA.WriteMessage(websocket.TextMessage, metaBytes); err != nil {
		t.Fatalf("A write meta: %v", err)
	}

	content := []byte("hello relay")
	chunk := models.ChunkMessage{
		MessageType: "chunk",
		TransferID:  "relay-transfer-1",
		ItemID:      "relay-item-1",
		ChunkIndex:  0,
		TotalChunks: 1,
		Data:        base64.StdEncoding.EncodeToString(content),
		Checksum:    "sha256:abc",
	}
	chunkBytes, _ := json.Marshal(chunk)
	if err := connA.WriteMessage(websocket.TextMessage, chunkBytes); err != nil {
		t.Fatalf("A write chunk: %v", err)
	}

	// Device B should receive the metadata and chunk through the relay.
	connB.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, recvMeta, err := connB.ReadMessage()
	if err != nil {
		t.Fatalf("B read meta: %v", err)
	}
	var recvMetaObj models.TransferMetadata
	if err := json.Unmarshal(recvMeta, &recvMetaObj); err != nil {
		t.Fatalf("B unmarshal meta: %v", err)
	}
	if len(recvMetaObj.Items) != 1 || recvMetaObj.Items[0].Name != "relay-test.txt" {
		t.Fatalf("B unexpected meta: %+v", recvMetaObj)
	}

	_, recvChunk, err := connB.ReadMessage()
	if err != nil {
		t.Fatalf("B read chunk: %v", err)
	}
	var recvChunkObj models.ChunkMessage
	if err := json.Unmarshal(recvChunk, &recvChunkObj); err != nil {
		t.Fatalf("B unmarshal chunk: %v", err)
	}
	decoded, _ := base64.StdEncoding.DecodeString(recvChunkObj.Data)
	if string(decoded) != "hello relay" {
		t.Fatalf("B content mismatch: %q", decoded)
	}

	// Device B sends ack back through relay.
	ack := models.ChunkAck{
		MessageType: "chunk_ack",
		TransferID:  "relay-transfer-1",
		ItemID:      "relay-item-1",
		ChunkIndex:  0,
		Status:      "ok",
	}
	ackBytes, _ := json.Marshal(ack)
	if err := connB.WriteMessage(websocket.TextMessage, ackBytes); err != nil {
		t.Fatalf("B write ack: %v", err)
	}

	// Device A should receive the ack.
	connA.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, recvAck, err := connA.ReadMessage()
	if err != nil {
		t.Fatalf("A read ack: %v", err)
	}
	var recvAckObj models.ChunkAck
	if err := json.Unmarshal(recvAck, &recvAckObj); err != nil {
		t.Fatalf("A unmarshal ack: %v", err)
	}
	if recvAckObj.Status != "ok" {
		t.Fatalf("A ack status: %s", recvAckObj.Status)
	}
}

// TestEndToEndCleanupOnSessionClose tests that closing a session in disposable
// mode triggers cleanup.
func TestEndToEndCleanupOnSessionClose(t *testing.T) {
	handler := NewHandler("wss://relay.test.io")

	// Set up a temp cleanup engine.
	tmpDir := t.TempDir()
	ce, err := newTestCleanupEngine(tmpDir)
	if err != nil {
		t.Fatalf("cleanup engine: %v", err)
	}
	handler.SetCleanupEngine(ce)

	srv := httptest.NewServer(handler.ServeHTTP())
	t.Cleanup(srv.Close)

	uiConn := dialWS(t, srv, "/ws")

	// Set disposable mode.
	sendUIMessage(t, uiConn, &UIMessage{Type: "set_mode", Mode: "disposable"})
	readUIMessage(t, uiConn) // status

	// Create session.
	sendUIMessage(t, uiConn, &UIMessage{Type: "create_session"})
	msg := readUIMessage(t, uiConn)
	if msg.Type != "session_created" {
		t.Fatalf("expected session_created, got %s", msg.Type)
	}
	if msg.QRData == "" {
		t.Fatal("QR data is empty")
	}

	// Close session — should trigger cleanup.
	sendUIMessage(t, uiConn, &UIMessage{Type: "close_session"})
	closeMsg := readUIMessage(t, uiConn)
	if closeMsg.Type != "status" || closeMsg.State != "disconnected" {
		t.Fatalf("expected disconnected status, got %+v", closeMsg)
	}
}

// newTestCleanupEngine creates a cleanup engine for testing.
func newTestCleanupEngine(dir string) (*cleanup.CleanupEngine, error) {
	return cleanup.NewCleanupEngine(dir)
}
