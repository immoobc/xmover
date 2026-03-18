package webui

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/xmover/xmover/internal/models"
)

const chunkSize = 1024 * 1024 // 1MB per chunk

// streamItem holds state for a chunked file upload from the desktop browser.
type streamItem struct {
	itemID      string
	transferID  string
	name        string
	size        int64
	mimeType    string
	totalChunks int
	sentChunks  int
	lastPct     int
}

func (h *Handler) handleSendFile(msg *UIMessage) {
	if msg.Data == "" {
		h.sendToUI(&UIMessage{Type: "error", Message: "文件数据为空"})
		return
	}

	data, err := base64.StdEncoding.DecodeString(msg.Data)
	if err != nil {
		h.sendToUI(&UIMessage{Type: "error", Message: "文件数据解码失败"})
		return
	}

	itemType := "file"
	if strings.HasPrefix(msg.MimeType, "image/") {
		itemType = "image"
	}

	checksum := sha256.Sum256(data)
	totalChunks := (len(data) + chunkSize - 1) / chunkSize
	if totalChunks == 0 {
		totalChunks = 1
	}

	item := models.TransferItem{
		ID:       generateID(),
		Type:     itemType,
		Name:     msg.Name,
		Size:     int64(len(data)),
		MimeType: msg.MimeType,
		Checksum: "sha256:" + hex.EncodeToString(checksum[:]),
		Chunks:   totalChunks,
	}

	h.mu.Lock()
	peer := h.peerConn
	h.mu.Unlock()

	if peer == nil {
		h.sendToUI(&UIMessage{Type: "error", Message: "未连接对端"})
		return
	}

	transferID := generateID()
	meta := &models.TransferMetadata{
		Version:     "1.0",
		MessageType: "transfer_metadata",
		TransferID:  transferID,
		Items:       []models.TransferItem{item},
		Timestamp:   time.Now(),
	}
	metaBytes, _ := json.Marshal(meta)
	if err := h.writeToPeer(peer, websocket.TextMessage, metaBytes); err != nil {
		h.sendToUI(&UIMessage{
			Type: "transfer_progress", ItemID: item.ID, ItemName: item.Name,
			Progress: 0, Status: "failed",
		})
		return
	}

	// Send data in chunks.
	lastReportedPct := 0
	for i := 0; i < totalChunks; i++ {
		start := i * chunkSize
		end := start + chunkSize
		if end > len(data) {
			end = len(data)
		}
		chunkData := base64.StdEncoding.EncodeToString(data[start:end])

		chunk := &models.ChunkMessage{
			MessageType: "chunk",
			TransferID:  transferID,
			ItemID:      item.ID,
			ChunkIndex:  i,
			TotalChunks: totalChunks,
			Data:        chunkData,
		}
		chunkBytes, _ := json.Marshal(chunk)
		if err := h.writeToPeer(peer, websocket.TextMessage, chunkBytes); err != nil {
			h.sendToUI(&UIMessage{
				Type: "transfer_progress", ItemID: item.ID, ItemName: item.Name,
				Progress: 0, Status: "failed",
			})
			return
		}

		pct := int(float64(i+1) / float64(totalChunks) * 100)
		if pct >= lastReportedPct+5 || i == totalChunks-1 {
			lastReportedPct = pct
			h.sendToUI(&UIMessage{
				Type: "transfer_progress", ItemID: item.ID, ItemName: item.Name,
				Progress: float64(i+1) / float64(totalChunks), Status: "sending",
			})
		}
	}

	h.sendToUI(&UIMessage{
		Type:       "transfer_complete",
		TransferID: item.ID,
		ItemID:     item.ID,
		Status:     "completed",
	})
}

// handleSendFileMeta handles the start of a chunked file send from the desktop browser.
// It sends transfer_metadata to the peer and stores state for subsequent chunks.
func (h *Handler) handleSendFileMeta(msg *UIMessage) {
	if msg.ItemID == "" || msg.Name == "" {
		h.sendToUI(&UIMessage{Type: "error", Message: "缺少文件元数据"})
		return
	}

	h.mu.Lock()
	peer := h.peerConn
	h.mu.Unlock()

	if peer == nil {
		h.sendToUI(&UIMessage{Type: "error", Message: "未连接对端"})
		return
	}

	itemType := "file"
	if strings.HasPrefix(msg.MimeType, "image/") {
		itemType = "image"
	}

	totalChunks := msg.TotalChunks
	if totalChunks <= 0 {
		totalChunks = 1
	}

	transferID := generateID()
	item := models.TransferItem{
		ID:       msg.ItemID,
		Type:     itemType,
		Name:     msg.Name,
		Size:     msg.Size,
		MimeType: msg.MimeType,
		Chunks:   totalChunks,
	}

	meta := &models.TransferMetadata{
		Version:     "1.0",
		MessageType: "transfer_metadata",
		TransferID:  transferID,
		Items:       []models.TransferItem{item},
		Timestamp:   time.Now(),
	}
	metaBytes, _ := json.Marshal(meta)
	if err := h.writeToPeer(peer, websocket.TextMessage, metaBytes); err != nil {
		h.sendToUI(&UIMessage{
			Type: "transfer_progress", ItemID: msg.ItemID, ItemName: msg.Name,
			Progress: 0, Status: "failed",
		})
		return
	}

	h.streamItemsMu.Lock()
	h.streamItems[msg.ItemID] = &streamItem{
		itemID:      msg.ItemID,
		transferID:  transferID,
		name:        msg.Name,
		size:        msg.Size,
		mimeType:    msg.MimeType,
		totalChunks: totalChunks,
	}
	h.streamItemsMu.Unlock()
}

// handleSendFileChunk handles a single chunk of a chunked file send.
// It forwards the chunk directly to the peer relay without accumulating.
// Progress is reported here — this reflects actual relay delivery speed.
func (h *Handler) handleSendFileChunk(msg *UIMessage) {
	h.streamItemsMu.Lock()
	si := h.streamItems[msg.ItemID]
	h.streamItemsMu.Unlock()

	if si == nil {
		h.sendToUI(&UIMessage{Type: "error", Message: "未知的文件传输: " + msg.ItemID})
		return
	}

	h.mu.Lock()
	peer := h.peerConn
	h.mu.Unlock()

	if peer == nil {
		h.sendToUI(&UIMessage{Type: "error", Message: "未连接对端"})
		return
	}

	chunk := &models.ChunkMessage{
		MessageType: "chunk",
		TransferID:  si.transferID,
		ItemID:      si.itemID,
		ChunkIndex:  msg.ChunkIndex,
		TotalChunks: si.totalChunks,
		Data:        msg.Data,
	}
	chunkBytes, _ := json.Marshal(chunk)
	if err := h.writeToPeer(peer, websocket.TextMessage, chunkBytes); err != nil {
		h.sendToUI(&UIMessage{
			Type: "transfer_progress", ItemID: si.itemID, ItemName: si.name,
			Progress: 0, Status: "failed",
		})
		return
	}

	si.sentChunks++
	pct := int(float64(si.sentChunks) / float64(si.totalChunks) * 100)
	if pct >= si.lastPct+5 || si.sentChunks == si.totalChunks {
		si.lastPct = pct
		h.sendToUI(&UIMessage{
			Type: "transfer_progress", ItemID: si.itemID, ItemName: si.name,
			Progress: float64(si.sentChunks) / float64(si.totalChunks), Status: "sending",
		})
	}

	// 通知前端可以发送下一个 chunk（流控）
	h.sendToUI(&UIMessage{
		Type:       "chunk_ack",
		ItemID:     si.itemID,
		ChunkIndex: msg.ChunkIndex,
	})

	// 所有 chunk 都已转发到 relay — 标记完成
	if si.sentChunks == si.totalChunks {
		h.streamItemsMu.Lock()
		delete(h.streamItems, si.itemID)
		h.streamItemsMu.Unlock()

		h.sendToUI(&UIMessage{
			Type:       "transfer_complete",
			TransferID: si.itemID,
			ItemID:     si.itemID,
			Status:     "completed",
		})
	}
}

// handleSendFileEnd handles the frontend signaling it has finished feeding chunks.
// The actual completion is handled in handleSendFileChunk when the last chunk is forwarded.
func (h *Handler) handleSendFileEnd(msg *UIMessage) {
	// No-op: completion is driven by handleSendFileChunk when sentChunks == totalChunks.
	// This message just means the browser finished reading the file from disk,
	// not that all chunks have been forwarded to the relay.
}

func (h *Handler) handleSendText(msg *UIMessage) {
	if msg.Text == "" {
		h.sendToUI(&UIMessage{Type: "error", Message: "文本内容为空"})
		return
	}

	textData := []byte(msg.Text)
	checksum := sha256.Sum256(textData)
	item := models.TransferItem{
		ID:       generateID(),
		Type:     "text",
		Name:     "text_message.txt",
		Size:     int64(len(textData)),
		MimeType: "text/plain",
		Checksum: "sha256:" + hex.EncodeToString(checksum[:]),
		Chunks:   1,
	}

	h.sendToUI(&UIMessage{
		Type:     "transfer_progress",
		ItemID:   item.ID,
		ItemName: "文本消息",
		Progress: 0.5,
		Status:   "sending",
	})

	h.mu.Lock()
	peer := h.peerConn
	h.mu.Unlock()

	if peer != nil {
		meta := &models.TransferMetadata{
			Version:     "1.0",
			MessageType: "transfer_metadata",
			TransferID:  generateID(),
			Items:       []models.TransferItem{item},
			Timestamp:   time.Now(),
		}
		metaBytes, _ := json.Marshal(meta)
		if err := h.writeToPeer(peer, websocket.TextMessage, metaBytes); err != nil {
			h.sendToUI(&UIMessage{
				Type: "transfer_progress", ItemID: item.ID, ItemName: "文本消息",
				Progress: 0, Status: "failed",
			})
			return
		}

		chunk := &models.ChunkMessage{
			MessageType: "chunk",
			TransferID:  meta.TransferID,
			ItemID:      item.ID,
			ChunkIndex:  0,
			TotalChunks: 1,
			Data:        base64.StdEncoding.EncodeToString(textData),
			Checksum:    item.Checksum,
		}
		chunkBytes, _ := json.Marshal(chunk)
		if err := h.writeToPeer(peer, websocket.TextMessage, chunkBytes); err != nil {
			h.sendToUI(&UIMessage{
				Type: "transfer_progress", ItemID: item.ID, ItemName: "文本消息",
				Progress: 0, Status: "failed",
			})
			return
		}
	}

	h.sendToUI(&UIMessage{
		Type:       "transfer_complete",
		TransferID: item.ID,
		ItemID:     item.ID,
		Status:     "completed",
	})
}
