package transfer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
	"github.com/xmover/xmover/internal/models"
)

// wsPair creates a connected pair of WebSocket connections for testing.
func wsPair(t *testing.T) (*websocket.Conn, *websocket.Conn) {
	t.Helper()
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	connCh := make(chan *websocket.Conn, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Fatalf("upgrade: %v", err)
		}
		connCh <- c
	}))
	t.Cleanup(srv.Close)

	url := "ws" + strings.TrimPrefix(srv.URL, "http")
	client, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	server := <-connCh
	t.Cleanup(func() { client.Close(); server.Close() })
	return client, server
}

func sha256Hex(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func TestSendReceiveSmallFile(t *testing.T) {
	senderConn, receiverConn := wsPair(t)
	sender := NewTransferEngine(senderConn)
	receiver := NewTransferEngine(receiverConn)

	content := []byte("hello world from xmover")
	item := models.TransferItem{
		ID:       "item-1",
		Type:     "file",
		Name:     "test.txt",
		Size:     int64(len(content)),
		MimeType: "text/plain",
		Checksum: "sha256:" + sha256Hex(content),
	}

	outDir := t.TempDir()
	errCh := make(chan error, 1)
	resultsCh := make(chan []models.TransferResult, 1)

	// Receiver goroutine.
	go func() {
		results, err := receiver.Receive(outDir, nil)
		errCh <- err
		resultsCh <- results
	}()

	// Send.
	sendResults, err := sender.Send([]models.TransferItem{item}, []io.Reader{bytes.NewReader(content)})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if sendResults[0].Status != "completed" {
		t.Fatalf("send status: %s, error: %s", sendResults[0].Status, sendResults[0].Error)
	}

	// Check receiver.
	if err := <-errCh; err != nil {
		t.Fatalf("receive: %v", err)
	}
	recvResults := <-resultsCh
	if recvResults[0].Status != "completed" {
		t.Fatalf("recv status: %s, error: %s", recvResults[0].Status, recvResults[0].Error)
	}

	// Verify file content.
	got, err := os.ReadFile(filepath.Join(outDir, "test.txt"))
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	if !bytes.Equal(got, content) {
		t.Fatalf("content mismatch: got %q, want %q", got, content)
	}
}

func TestSendReceiveTextItem(t *testing.T) {
	senderConn, receiverConn := wsPair(t)
	sender := NewTransferEngine(senderConn)
	receiver := NewTransferEngine(receiverConn)

	text := []byte("这是一段中文文本 with emoji 🎉")
	item := models.TransferItem{
		ID:       "text-1",
		Type:     "text",
		Name:     "note.txt",
		Size:     int64(len(text)),
		MimeType: "text/plain",
		Checksum: "sha256:" + sha256Hex(text),
	}

	outDir := t.TempDir()
	errCh := make(chan error, 1)

	go func() {
		_, err := receiver.Receive(outDir, nil)
		errCh <- err
	}()

	_, err := sender.Send([]models.TransferItem{item}, []io.Reader{bytes.NewReader(text)})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if err := <-errCh; err != nil {
		t.Fatalf("receive: %v", err)
	}

	got, _ := os.ReadFile(filepath.Join(outDir, "note.txt"))
	if !bytes.Equal(got, text) {
		t.Fatalf("text mismatch")
	}
}

func TestSendReceiveChunked(t *testing.T) {
	senderConn, receiverConn := wsPair(t)
	sender := NewTransferEngine(senderConn)
	receiver := NewTransferEngine(receiverConn)

	// Lower threshold and chunk size to test chunking with small data.
	sender.SetChunkSize(64)
	sender.SetChunkThreshold(100)

	data := bytes.Repeat([]byte("ABCDEFGH"), 32) // 256 bytes, > 100 threshold
	item := models.TransferItem{
		ID:       "big-1",
		Type:     "file",
		Name:     "bigfile.bin",
		Size:     int64(len(data)),
		MimeType: "application/octet-stream",
		Checksum: "sha256:" + sha256Hex(data),
	}

	outDir := t.TempDir()
	errCh := make(chan error, 1)
	resultsCh := make(chan []models.TransferResult, 1)

	go func() {
		results, err := receiver.Receive(outDir, nil)
		errCh <- err
		resultsCh <- results
	}()

	// Force the item to go through chunked path by setting Size > threshold.
	results, err := sender.Send([]models.TransferItem{item}, []io.Reader{bytes.NewReader(data)})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if results[0].Status != "completed" {
		t.Fatalf("send status: %s, error: %s", results[0].Status, results[0].Error)
	}

	if err := <-errCh; err != nil {
		t.Fatalf("receive: %v", err)
	}
	recvResults := <-resultsCh
	if recvResults[0].Status != "completed" {
		t.Fatalf("recv status: %s, error: %s", recvResults[0].Status, recvResults[0].Error)
	}

	got, _ := os.ReadFile(filepath.Join(outDir, "bigfile.bin"))
	if !bytes.Equal(got, data) {
		t.Fatalf("chunked content mismatch: got %d bytes, want %d", len(got), len(data))
	}
}

func TestBidirectionalTransfer(t *testing.T) {
	connA, connB := wsPair(t)
	engineA := NewTransferEngine(connA)
	engineB := NewTransferEngine(connB)

	contentA := []byte("from A to B")
	itemA := models.TransferItem{
		ID: "a2b", Type: "file", Name: "fromA.txt",
		Size: int64(len(contentA)), MimeType: "text/plain",
		Checksum: "sha256:" + sha256Hex(contentA),
	}

	outB := t.TempDir()
	errCh := make(chan error, 1)

	// A sends to B.
	go func() {
		_, err := engineB.Receive(outB, nil)
		errCh <- err
	}()

	_, err := engineA.Send([]models.TransferItem{itemA}, []io.Reader{bytes.NewReader(contentA)})
	if err != nil {
		t.Fatalf("A->B send: %v", err)
	}
	if err := <-errCh; err != nil {
		t.Fatalf("A->B receive: %v", err)
	}

	got, _ := os.ReadFile(filepath.Join(outB, "fromA.txt"))
	if !bytes.Equal(got, contentA) {
		t.Fatal("A->B content mismatch")
	}

	// Now B sends to A using the same connections (bidirectional).
	contentB := []byte("from B to A")
	itemB := models.TransferItem{
		ID: "b2a", Type: "file", Name: "fromB.txt",
		Size: int64(len(contentB)), MimeType: "text/plain",
		Checksum: "sha256:" + sha256Hex(contentB),
	}

	outA := t.TempDir()
	go func() {
		_, err := engineA.Receive(outA, nil)
		errCh <- err
	}()

	_, err = engineB.Send([]models.TransferItem{itemB}, []io.Reader{bytes.NewReader(contentB)})
	if err != nil {
		t.Fatalf("B->A send: %v", err)
	}
	if err := <-errCh; err != nil {
		t.Fatalf("B->A receive: %v", err)
	}

	got, _ = os.ReadFile(filepath.Join(outA, "fromB.txt"))
	if !bytes.Equal(got, contentB) {
		t.Fatal("B->A content mismatch")
	}
}
