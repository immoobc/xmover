// Package models defines the core data structures for X Mover,
// including transfer metadata, chunk protocol messages, QR code data,
// and session information.
package models

import (
	"encoding/json"
	"time"
)

// TransferItem represents a single item to be transferred.
type TransferItem struct {
	ID        string `json:"id"`
	Type      string `json:"type"` // "file", "image", "text"
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	MimeType  string `json:"mimeType"`
	Checksum  string `json:"checksum"` // "sha256:..."
	Chunks    int    `json:"chunks,omitempty"`
	ChunkSize int    `json:"chunkSize,omitempty"`
}

// TransferMetadata is the JSON envelope wrapping transfer items.
type TransferMetadata struct {
	Version     string         `json:"version"`
	MessageType string         `json:"messageType"`
	TransferID  string         `json:"transferId"`
	Items       []TransferItem `json:"items"`
	Timestamp   time.Time      `json:"timestamp"`
}

// ChunkMessage represents a single chunk of data in the chunk transfer protocol.
type ChunkMessage struct {
	MessageType string `json:"messageType"` // "chunk"
	TransferID  string `json:"transferId"`
	ItemID      string `json:"itemId"`
	ChunkIndex  int    `json:"chunkIndex"`
	TotalChunks int    `json:"totalChunks"`
	Data        string `json:"data"`     // base64-encoded
	Checksum    string `json:"checksum"` // "sha256:chunk-hash"
}

// ChunkAck is the acknowledgement message for a received chunk.
type ChunkAck struct {
	MessageType string `json:"messageType"` // "chunk_ack"
	TransferID  string `json:"transferId"`
	ItemID      string `json:"itemId"`
	ChunkIndex  int    `json:"chunkIndex"`
	Status      string `json:"status"` // "ok" or "error"
}

// QRCodeData contains the information encoded in a pairing QR code.
type QRCodeData struct {
	Version  int    `json:"v"`
	Token    string `json:"t"`
	RelayURL string `json:"r"`
}

// SessionInfo holds the information returned when a session is created,
// including the QR code data for pairing.
type SessionInfo struct {
	SessionID  string `json:"sessionId"`
	Token      string `json:"token"`
	RelayURL   string `json:"relayUrl"`
	QRCodeData string `json:"qrCodeData"` // JSON-encoded QRCodeData
}

// Session represents an active pairing session between two devices.
type Session struct {
	SessionID string    `json:"sessionId"`
	Token     string    `json:"token"`
	Status    string    `json:"status"` // "connecting", "connected", "disconnected"
	CreatedAt time.Time `json:"createdAt"`
}

// TransferResult holds the outcome of a transfer operation.
type TransferResult struct {
	TransferID       string `json:"transferId"`
	Status           string `json:"status"` // "completed", "failed", "cancelled"
	BytesTransferred int64  `json:"bytesTransferred"`
	Error            string `json:"error,omitempty"`
}

// MarshalTransferMetadata serializes a TransferMetadata to JSON bytes.
func MarshalTransferMetadata(m *TransferMetadata) ([]byte, error) {
	return json.Marshal(m)
}

// UnmarshalTransferMetadata deserializes JSON bytes into a TransferMetadata.
func UnmarshalTransferMetadata(data []byte) (*TransferMetadata, error) {
	var m TransferMetadata
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// MarshalQRCodeData serializes QRCodeData to JSON bytes.
func MarshalQRCodeData(q *QRCodeData) ([]byte, error) {
	return json.Marshal(q)
}

// UnmarshalQRCodeData deserializes JSON bytes into QRCodeData.
func UnmarshalQRCodeData(data []byte) (*QRCodeData, error) {
	var q QRCodeData
	if err := json.Unmarshal(data, &q); err != nil {
		return nil, err
	}
	return &q, nil
}
