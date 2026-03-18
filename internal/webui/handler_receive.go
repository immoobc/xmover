package webui

import (
	"encoding/json"
	"log"

	"github.com/gorilla/websocket"
	"github.com/xmover/xmover/internal/models"
)

// waitForPeerAndForward waits for the first message from the relay connection,
// which indicates the peer has connected and the bridge is active.
// Then it notifies the UI and continues forwarding messages.
// Chunks are streamed directly to the UI to avoid accumulating large files in memory.
func (h *Handler) waitForPeerAndForward(conn *websocket.Conn) {
	itemNames := make(map[string]string)
	itemTypes := make(map[string]string)
	itemMimes := make(map[string]string)
	itemSizes := make(map[string]int64)
	itemTotalChunks := make(map[string]int)

	peerNotified := false
	lastPct := make(map[string]int)

	for {
		_, msgBytes, err := conn.ReadMessage()
		if err != nil {
			log.Printf("[waitForPeer] read error: %v", err)
			// Don't clear peerConn here — the reconnect loop in handler.go manages that
			return
		}

		if !peerNotified {
			peerNotified = true
			log.Printf("[waitForPeer] peer connected (first message received)")
			h.mu.Lock()
			h.peerConnected = true
			h.mu.Unlock()
			h.sendToUI(&UIMessage{
				Type:  "peer_connected",
				State: "connected",
			})
		}

		var raw map[string]any
		if err := json.Unmarshal(msgBytes, &raw); err != nil {
			log.Printf("[waitForPeer] json unmarshal error: %v", err)
			continue
		}

		msgType, _ := raw["messageType"].(string)
		log.Printf("[waitForPeer] received messageType=%s", msgType)
		switch msgType {
		case "transfer_metadata":
			var meta models.TransferMetadata
			if err := json.Unmarshal(msgBytes, &meta); err == nil {
				for _, item := range meta.Items {
					itemNames[item.ID] = item.Name
					itemTypes[item.ID] = item.Type
					itemMimes[item.ID] = item.MimeType
					itemSizes[item.ID] = item.Size
					totalChunks := 1
					if item.Chunks > 0 {
						totalChunks = item.Chunks
					}
					itemTotalChunks[item.ID] = totalChunks
					// Notify UI about incoming item metadata
					h.sendToUI(&UIMessage{
						Type: "item_start",
						Item: &models.TransferItem{
							ID:       item.ID,
							Type:     item.Type,
							Name:     item.Name,
							Size:     item.Size,
							MimeType: item.MimeType,
							Chunks:   totalChunks,
						},
					})
				}
			}
		case "chunk":
			var chunk models.ChunkMessage
			if err := json.Unmarshal(msgBytes, &chunk); err == nil {
				totalChunks := chunk.TotalChunks
				if totalChunks == 0 {
					totalChunks = 1
				}
				name := itemNames[chunk.ItemID]
				if name == "" {
					name = chunk.ItemID
				}

				pct := int(float64(chunk.ChunkIndex+1) / float64(totalChunks) * 100)
				prev := lastPct[chunk.ItemID]
				if pct >= prev+5 || chunk.ChunkIndex == 0 || chunk.ChunkIndex == totalChunks-1 {
					lastPct[chunk.ItemID] = pct
				}

				// Stream chunk directly to UI — no accumulation in Go memory
				h.sendToUI(&UIMessage{
					Type:        "item_chunk",
					ItemID:      chunk.ItemID,
					ItemName:    name,
					ChunkIndex:  chunk.ChunkIndex,
					TotalChunks: totalChunks,
					Data:        chunk.Data,
					Progress:    float64(chunk.ChunkIndex+1) / float64(totalChunks),
					Status:      "receiving",
				})

				ack := &models.ChunkAck{
					MessageType: "chunk_ack",
					TransferID:  chunk.TransferID,
					ItemID:      chunk.ItemID,
					ChunkIndex:  chunk.ChunkIndex,
					Status:      "ok",
				}
				ackBytes, _ := json.Marshal(ack)
				h.writeToPeer(conn, websocket.TextMessage, ackBytes)

				if chunk.ChunkIndex == totalChunks-1 {
					delete(lastPct, chunk.ItemID)
					log.Printf("[waitForPeer] item complete: %s", name)
					h.sendToUI(&UIMessage{
						Type:   "item_done",
						ItemID: chunk.ItemID,
						Item: &models.TransferItem{
							ID:       chunk.ItemID,
							Type:     itemTypes[chunk.ItemID],
							Name:     name,
							Size:     itemSizes[chunk.ItemID],
							MimeType: itemMimes[chunk.ItemID],
						},
					})
					delete(itemNames, chunk.ItemID)
					delete(itemTypes, chunk.ItemID)
					delete(itemMimes, chunk.ItemID)
					delete(itemSizes, chunk.ItemID)
					delete(itemTotalChunks, chunk.ItemID)
				}
			}
		case "chunk_ack":
			// Ignore acks from peer
		}
	}
}

// forwardPeerToUI reads messages from the peer connection and forwards
// relevant events to the Web UI.
// Chunks are streamed directly to avoid accumulating large files in memory.
func (h *Handler) forwardPeerToUI(conn *websocket.Conn) {
	itemNames := make(map[string]string)
	itemTypes := make(map[string]string)
	itemMimes := make(map[string]string)
	itemSizes := make(map[string]int64)
	itemTotalChunks := make(map[string]int)
	lastPct := make(map[string]int)

	for {
		_, msgBytes, err := conn.ReadMessage()
		if err != nil {
			// Don't clear peerConn here — the reconnect loop manages that
			return
		}

		var raw map[string]interface{}
		if err := json.Unmarshal(msgBytes, &raw); err != nil {
			continue
		}

		msgType, _ := raw["messageType"].(string)
		switch msgType {
		case "transfer_metadata":
			var meta models.TransferMetadata
			if err := json.Unmarshal(msgBytes, &meta); err == nil {
				for _, item := range meta.Items {
					itemNames[item.ID] = item.Name
					itemTypes[item.ID] = item.Type
					itemMimes[item.ID] = item.MimeType
					itemSizes[item.ID] = item.Size
					totalChunks := 1
					if item.Chunks > 0 {
						totalChunks = item.Chunks
					}
					itemTotalChunks[item.ID] = totalChunks
					h.sendToUI(&UIMessage{
						Type: "item_start",
						Item: &models.TransferItem{
							ID:       item.ID,
							Type:     item.Type,
							Name:     item.Name,
							Size:     item.Size,
							MimeType: item.MimeType,
							Chunks:   totalChunks,
						},
					})
				}
			}
		case "chunk":
			var chunk models.ChunkMessage
			if err := json.Unmarshal(msgBytes, &chunk); err == nil {
				totalChunks := chunk.TotalChunks
				if totalChunks == 0 {
					totalChunks = 1
				}
				name := itemNames[chunk.ItemID]
				if name == "" {
					name = chunk.ItemID
				}

				pct := int(float64(chunk.ChunkIndex+1) / float64(totalChunks) * 100)
				prev := lastPct[chunk.ItemID]
				if pct >= prev+5 || chunk.ChunkIndex == 0 || chunk.ChunkIndex == totalChunks-1 {
					lastPct[chunk.ItemID] = pct
				}

				// Stream chunk directly to UI
				h.sendToUI(&UIMessage{
					Type:        "item_chunk",
					ItemID:      chunk.ItemID,
					ItemName:    name,
					ChunkIndex:  chunk.ChunkIndex,
					TotalChunks: totalChunks,
					Data:        chunk.Data,
					Progress:    float64(chunk.ChunkIndex+1) / float64(totalChunks),
					Status:      "receiving",
				})

				ack := &models.ChunkAck{
					MessageType: "chunk_ack",
					TransferID:  chunk.TransferID,
					ItemID:      chunk.ItemID,
					ChunkIndex:  chunk.ChunkIndex,
					Status:      "ok",
				}
				ackBytes, _ := json.Marshal(ack)
				h.writeToPeer(conn, websocket.TextMessage, ackBytes)

				if chunk.ChunkIndex == totalChunks-1 {
					delete(lastPct, chunk.ItemID)
					h.sendToUI(&UIMessage{
						Type:   "item_done",
						ItemID: chunk.ItemID,
						Item: &models.TransferItem{
							ID:       chunk.ItemID,
							Type:     itemTypes[chunk.ItemID],
							Name:     name,
							Size:     itemSizes[chunk.ItemID],
							MimeType: itemMimes[chunk.ItemID],
						},
					})
					delete(itemNames, chunk.ItemID)
					delete(itemTypes, chunk.ItemID)
					delete(itemMimes, chunk.ItemID)
					delete(itemSizes, chunk.ItemID)
					delete(itemTotalChunks, chunk.ItemID)
				}
			}
		}
	}
}
