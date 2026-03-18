// Package transfer implements the TransferEngine which handles file transfer
// logic including sending, receiving, chunked transfer for large files, and
// resume capability.
package transfer

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/xmover/xmover/internal/models"
)

const (
	// DefaultChunkSize is 1MB per chunk for large file transfers.
	DefaultChunkSize = 1024 * 1024

	// LargeFileThreshold is 100MB — files above this are chunked.
	LargeFileThreshold = 100 * 1024 * 1024

	// MaxConcurrentItems is the max number of items transferred concurrently.
	MaxConcurrentItems = 10
)

// ProgressCallback is called with transfer progress updates.
type ProgressCallback func(item models.TransferItem, progress float64)

// TransferEngine handles file transfer logic over a WebSocket connection.
type TransferEngine struct {
	conn           *websocket.Conn
	chunkSize      int
	chunkThreshold int64
	mu             sync.Mutex

	// resumeState tracks completed chunk indices per item for resume.
	resumeState map[string]map[int]bool
}

// NewTransferEngine creates a TransferEngine with the given WebSocket connection.
func NewTransferEngine(conn *websocket.Conn) *TransferEngine {
	return &TransferEngine{
		conn:           conn,
		chunkSize:      DefaultChunkSize,
		chunkThreshold: LargeFileThreshold,
		resumeState:    make(map[string]map[int]bool),
	}
}

// SetChunkSize overrides the default chunk size (useful for testing).
func (te *TransferEngine) SetChunkSize(size int) {
	te.chunkSize = size
}

// SetChunkThreshold overrides the large file threshold (useful for testing).
func (te *TransferEngine) SetChunkThreshold(threshold int64) {
	te.chunkThreshold = threshold
}

// Send transmits one or more items to the connected peer.
// Each TransferItem is paired with an io.Reader providing its content.
func (te *TransferEngine) Send(items []models.TransferItem, readers []io.Reader) ([]models.TransferResult, error) {
	if len(items) != len(readers) {
		return nil, fmt.Errorf("items and readers count mismatch: %d vs %d", len(items), len(readers))
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("no items to send")
	}

	// Fill chunk info for large files.
	for i := range items {
		if items[i].Size > te.chunkThreshold {
			items[i].ChunkSize = te.chunkSize
			items[i].Chunks = int((items[i].Size + int64(te.chunkSize) - 1) / int64(te.chunkSize))
		}
	}

	// Send transfer metadata envelope.
	meta := buildTransferMetadata(items)
	if err := te.writeJSON(meta); err != nil {
		return nil, fmt.Errorf("send metadata: %w", err)
	}

	results := make([]models.TransferResult, len(items))
	for i, item := range items {
		results[i] = te.sendItem(item, readers[i], meta.TransferID)
	}
	return results, nil
}

// sendItem sends a single transfer item. Uses chunked transfer for large files.
func (te *TransferEngine) sendItem(item models.TransferItem, reader io.Reader, transferID string) models.TransferResult {
	result := models.TransferResult{TransferID: transferID, Status: "completed"}

	if item.Size > te.chunkThreshold {
		return te.sendChunked(item, reader, transferID)
	}

	// Small file: single chunk.
	data, err := io.ReadAll(reader)
	if err != nil {
		return failResult(transferID, "read item: %v", err)
	}

	chunk := models.ChunkMessage{
		MessageType: "chunk",
		TransferID:  transferID,
		ItemID:      item.ID,
		ChunkIndex:  0,
		TotalChunks: 1,
		Data:        base64.StdEncoding.EncodeToString(data),
		Checksum:    "sha256:" + ComputeSHA256(data),
	}

	if err := te.writeJSON(chunk); err != nil {
		return failResult(transferID, "send chunk: %v", err)
	}

	ack, err := te.readChunkAck()
	if err != nil {
		return failResult(transferID, "read ack: %v", err)
	}
	if ack.Status != "ok" {
		return failResult(transferID, "receiver rejected chunk")
	}

	result.BytesTransferred = int64(len(data))
	return result
}

// sendChunked sends a large file in chunks with ack-per-chunk protocol.
// Supports resume by skipping already-completed chunks.
func (te *TransferEngine) sendChunked(item models.TransferItem, reader io.Reader, transferID string) models.TransferResult {
	totalChunks := int((item.Size + int64(te.chunkSize) - 1) / int64(te.chunkSize))
	buf := make([]byte, te.chunkSize)
	var totalSent int64

	completedChunks := te.getCompletedChunks(item.ID)

	for i := 0; i < totalChunks; i++ {
		// Calculate expected bytes for this chunk.
		expected := te.chunkSize
		remaining := item.Size - int64(i)*int64(te.chunkSize)
		if remaining < int64(expected) {
			expected = int(remaining)
		}

		// Skip already-completed chunks (resume support).
		if completedChunks[i] {
			if _, err := io.CopyN(io.Discard, reader, int64(expected)); err != nil {
				return failResult(transferID, "skip chunk %d: %v", i, err)
			}
			totalSent += int64(expected)
			continue
		}

		n, err := io.ReadFull(reader, buf[:expected])
		if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
			return failResult(transferID, "read chunk %d: %v", i, err)
		}

		chunkData := buf[:n]
		chunk := models.ChunkMessage{
			MessageType: "chunk",
			TransferID:  transferID,
			ItemID:      item.ID,
			ChunkIndex:  i,
			TotalChunks: totalChunks,
			Data:        base64.StdEncoding.EncodeToString(chunkData),
			Checksum:    "sha256:" + ComputeSHA256(chunkData),
		}

		if err := te.writeJSON(chunk); err != nil {
			return failResult(transferID, "send chunk %d: %v", i, err)
		}

		ack, err := te.readChunkAck()
		if err != nil {
			return failResult(transferID, "read ack chunk %d: %v", i, err)
		}
		if ack.Status != "ok" {
			return failResult(transferID, "chunk %d rejected", i)
		}

		te.markChunkCompleted(item.ID, i)
		totalSent += int64(n)
	}

	return models.TransferResult{
		TransferID:       transferID,
		Status:           "completed",
		BytesTransferred: totalSent,
	}
}

// Receive handles incoming transfer items, writing files to outputDir.
// The callback is called with progress updates for each item.
func (te *TransferEngine) Receive(outputDir string, callback ProgressCallback) ([]models.TransferResult, error) {
	_, metaBytes, err := te.conn.ReadMessage()
	if err != nil {
		return nil, fmt.Errorf("read metadata: %w", err)
	}

	var meta models.TransferMetadata
	if err := json.Unmarshal(metaBytes, &meta); err != nil {
		return nil, fmt.Errorf("unmarshal metadata: %w", err)
	}

	if err := os.MkdirAll(outputDir, 0755); err != nil {
		return nil, fmt.Errorf("create output dir: %w", err)
	}

	results := make([]models.TransferResult, len(meta.Items))
	for i, item := range meta.Items {
		results[i] = te.receiveItem(item, meta.TransferID, outputDir, callback)
	}
	return results, nil
}

// receiveItem receives a single item, handling both small and chunked transfers.
func (te *TransferEngine) receiveItem(item models.TransferItem, transferID, outputDir string, callback ProgressCallback) models.TransferResult {
	totalChunks := 1
	if item.Chunks > 0 {
		totalChunks = item.Chunks
	}

	outPath := filepath.Join(outputDir, item.Name)

	var collected []byte
	var file *os.File

	if item.Type != "text" {
		var err error
		file, err = os.Create(outPath)
		if err != nil {
			return failResult(transferID, "create file: %v", err)
		}
		defer file.Close()
	}

	var totalReceived int64

	for chunkIdx := 0; chunkIdx < totalChunks; chunkIdx++ {
		chunk, err := te.readChunkMessage()
		if err != nil {
			return failResult(transferID, "read chunk %d: %v", chunkIdx, err)
		}

		if chunk.ItemID != item.ID || chunk.TransferID != transferID {
			te.sendChunkAck(transferID, item.ID, chunkIdx, "error")
			return failResult(transferID, "unexpected chunk for item %s", chunk.ItemID)
		}

		data, err := base64.StdEncoding.DecodeString(chunk.Data)
		if err != nil {
			te.sendChunkAck(transferID, item.ID, chunkIdx, "error")
			return failResult(transferID, "decode chunk %d: %v", chunkIdx, err)
		}

		// Verify checksum.
		if chunk.Checksum != "" {
			actual := "sha256:" + ComputeSHA256(data)
			if chunk.Checksum != actual {
				te.sendChunkAck(transferID, item.ID, chunkIdx, "error")
				return failResult(transferID, "checksum mismatch chunk %d", chunkIdx)
			}
		}

		if item.Type == "text" {
			collected = append(collected, data...)
		} else {
			if _, err := file.Write(data); err != nil {
				te.sendChunkAck(transferID, item.ID, chunkIdx, "error")
				return failResult(transferID, "write chunk %d: %v", chunkIdx, err)
			}
		}

		totalReceived += int64(len(data))
		te.sendChunkAck(transferID, item.ID, chunkIdx, "ok")

		if callback != nil {
			callback(item, float64(chunkIdx+1)/float64(totalChunks))
		}
	}

	// For text items, write collected data to file.
	if item.Type == "text" {
		if err := os.WriteFile(outPath, collected, 0644); err != nil {
			return failResult(transferID, "write text: %v", err)
		}
	}

	return models.TransferResult{
		TransferID:       transferID,
		Status:           "completed",
		BytesTransferred: totalReceived,
	}
}

// Retry re-sends a previously failed transfer item, leveraging resume state.
func (te *TransferEngine) Retry(item models.TransferItem, reader io.Reader, transferID string) (models.TransferResult, error) {
	meta := buildTransferMetadata([]models.TransferItem{item})
	meta.TransferID = transferID
	if err := te.writeJSON(meta); err != nil {
		return models.TransferResult{}, fmt.Errorf("send retry metadata: %w", err)
	}
	return te.sendItem(item, reader, transferID), nil
}

// GetResumeState returns the set of completed chunk indices for an item.
func (te *TransferEngine) GetResumeState(itemID string) map[int]bool {
	te.mu.Lock()
	defer te.mu.Unlock()
	if s, ok := te.resumeState[itemID]; ok {
		cp := make(map[int]bool, len(s))
		for k, v := range s {
			cp[k] = v
		}
		return cp
	}
	return nil
}

// ClearResumeState removes resume tracking for an item.
func (te *TransferEngine) ClearResumeState(itemID string) {
	te.mu.Lock()
	defer te.mu.Unlock()
	delete(te.resumeState, itemID)
}

// --- Internal helpers ---

func (te *TransferEngine) writeJSON(v interface{}) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	te.mu.Lock()
	defer te.mu.Unlock()
	return te.conn.WriteMessage(websocket.TextMessage, data)
}

func (te *TransferEngine) readChunkAck() (*models.ChunkAck, error) {
	_, data, err := te.conn.ReadMessage()
	if err != nil {
		return nil, err
	}
	var ack models.ChunkAck
	if err := json.Unmarshal(data, &ack); err != nil {
		return nil, fmt.Errorf("unmarshal ack: %w", err)
	}
	return &ack, nil
}

func (te *TransferEngine) readChunkMessage() (*models.ChunkMessage, error) {
	_, data, err := te.conn.ReadMessage()
	if err != nil {
		return nil, err
	}
	var chunk models.ChunkMessage
	if err := json.Unmarshal(data, &chunk); err != nil {
		return nil, fmt.Errorf("unmarshal chunk: %w", err)
	}
	return &chunk, nil
}

func (te *TransferEngine) sendChunkAck(transferID, itemID string, chunkIndex int, status string) {
	ack := models.ChunkAck{
		MessageType: "chunk_ack",
		TransferID:  transferID,
		ItemID:      itemID,
		ChunkIndex:  chunkIndex,
		Status:      status,
	}
	data, _ := json.Marshal(ack)
	te.mu.Lock()
	defer te.mu.Unlock()
	_ = te.conn.WriteMessage(websocket.TextMessage, data)
}

func (te *TransferEngine) getCompletedChunks(itemID string) map[int]bool {
	te.mu.Lock()
	defer te.mu.Unlock()
	if s, ok := te.resumeState[itemID]; ok {
		return s
	}
	return make(map[int]bool)
}

func (te *TransferEngine) markChunkCompleted(itemID string, chunkIndex int) {
	te.mu.Lock()
	defer te.mu.Unlock()
	if te.resumeState[itemID] == nil {
		te.resumeState[itemID] = make(map[int]bool)
	}
	te.resumeState[itemID][chunkIndex] = true
}

func buildTransferMetadata(items []models.TransferItem) *models.TransferMetadata {
	return &models.TransferMetadata{
		Version:     "1.0",
		MessageType: "transfer_metadata",
		TransferID:  generateTransferID(),
		Items:       items,
		Timestamp:   time.Now(),
	}
}

func generateTransferID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ComputeSHA256 returns the hex-encoded SHA-256 hash of data.
func ComputeSHA256(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func failResult(transferID string, format string, args ...interface{}) models.TransferResult {
	return models.TransferResult{
		TransferID: transferID,
		Status:     "failed",
		Error:      fmt.Sprintf(format, args...),
	}
}
