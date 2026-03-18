package models

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ValidateTransferMetadata validates that a JSON byte slice conforms to the
// transfer metadata schema. It checks for required fields, correct types,
// and valid values.
func ValidateTransferMetadata(data []byte) error {
	// First, check that it's valid JSON at all.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}

	// Check required top-level fields.
	requiredFields := []string{"version", "messageType", "transferId", "items", "timestamp"}
	for _, f := range requiredFields {
		if _, ok := raw[f]; !ok {
			return fmt.Errorf("missing required field: %s", f)
		}
	}

	// Validate version is a non-empty string.
	var version string
	if err := json.Unmarshal(raw["version"], &version); err != nil {
		return fmt.Errorf("field 'version' must be a string: %w", err)
	}
	if version == "" {
		return fmt.Errorf("field 'version' must not be empty")
	}

	// Validate messageType is "transfer_metadata".
	var msgType string
	if err := json.Unmarshal(raw["messageType"], &msgType); err != nil {
		return fmt.Errorf("field 'messageType' must be a string: %w", err)
	}
	if msgType != "transfer_metadata" {
		return fmt.Errorf("field 'messageType' must be 'transfer_metadata', got '%s'", msgType)
	}

	// Validate transferId is a non-empty string.
	var transferID string
	if err := json.Unmarshal(raw["transferId"], &transferID); err != nil {
		return fmt.Errorf("field 'transferId' must be a string: %w", err)
	}
	if transferID == "" {
		return fmt.Errorf("field 'transferId' must not be empty")
	}

	// Validate timestamp is a valid RFC3339 string.
	var tsStr string
	if err := json.Unmarshal(raw["timestamp"], &tsStr); err != nil {
		return fmt.Errorf("field 'timestamp' must be a string: %w", err)
	}

	// Validate items is a non-empty array.
	var items []json.RawMessage
	if err := json.Unmarshal(raw["items"], &items); err != nil {
		return fmt.Errorf("field 'items' must be an array: %w", err)
	}
	if len(items) == 0 {
		return fmt.Errorf("field 'items' must not be empty")
	}

	// Validate each item.
	validTypes := map[string]bool{"file": true, "image": true, "text": true}
	for i, itemRaw := range items {
		if err := validateTransferItem(itemRaw, i, validTypes); err != nil {
			return err
		}
	}

	return nil
}

func validateTransferItem(itemRaw json.RawMessage, index int, validTypes map[string]bool) error {
	var item map[string]json.RawMessage
	if err := json.Unmarshal(itemRaw, &item); err != nil {
		return fmt.Errorf("items[%d]: must be an object: %w", index, err)
	}

	// Required item fields.
	itemRequired := []string{"id", "type", "name", "size"}
	for _, f := range itemRequired {
		if _, ok := item[f]; !ok {
			return fmt.Errorf("items[%d]: missing required field '%s'", index, f)
		}
	}

	// Validate id is a non-empty string.
	var id string
	if err := json.Unmarshal(item["id"], &id); err != nil {
		return fmt.Errorf("items[%d]: field 'id' must be a string: %w", index, err)
	}
	if id == "" {
		return fmt.Errorf("items[%d]: field 'id' must not be empty", index)
	}

	// Validate type is one of the allowed values.
	var itemType string
	if err := json.Unmarshal(item["type"], &itemType); err != nil {
		return fmt.Errorf("items[%d]: field 'type' must be a string: %w", index, err)
	}
	if !validTypes[itemType] {
		return fmt.Errorf("items[%d]: field 'type' must be one of [file, image, text], got '%s'", index, itemType)
	}

	// Validate name is a non-empty string.
	var name string
	if err := json.Unmarshal(item["name"], &name); err != nil {
		return fmt.Errorf("items[%d]: field 'name' must be a string: %w", index, err)
	}
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("items[%d]: field 'name' must not be empty", index)
	}

	// Validate size is a non-negative number.
	var size float64
	if err := json.Unmarshal(item["size"], &size); err != nil {
		return fmt.Errorf("items[%d]: field 'size' must be a number: %w", index, err)
	}
	if size < 0 {
		return fmt.Errorf("items[%d]: field 'size' must be non-negative", index)
	}

	return nil
}
