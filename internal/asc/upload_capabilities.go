package asc

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Upload operations contain presigned mutation URLs and request headers.
// The raw CLI API deliberately returns the original JSON; never expose these
// capabilities to MCP clients, including callers with only a read scope.
func redactUploadCapabilities(data json.RawMessage, limit int) (json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, ErrInvalidJSON
	}
	removeUploadOperations(value)
	// Re-encode even unchanged data so duplicate parent keys cannot preserve a
	// discarded capability-bearing object in the original byte sequence.
	safe, err := json.Marshal(value)
	if err != nil {
		return nil, ErrInvalidJSON
	}
	if len(safe) > limit {
		return nil, ErrOutputLimit
	}
	return safe, nil
}

func removeUploadOperations(value any) {
	switch node := value.(type) {
	case map[string]any:
		for key, child := range node {
			if strings.EqualFold(key, "uploadOperations") {
				delete(node, key)
			} else {
				removeUploadOperations(child)
			}
		}
	case []any:
		for _, child := range node {
			removeUploadOperations(child)
		}
	}
}
