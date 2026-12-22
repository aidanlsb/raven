package cli

import (
	"encoding/json"
)

// This file holds small, package-wide helpers for decoding values out of the
// generic canonical response envelope (map[string]interface{}) into concrete
// Go types for rendering.

func stringValue(raw interface{}) string {
	switch value := raw.(type) {
	case string:
		return value
	default:
		return ""
	}
}

func intFromAny(raw interface{}) int {
	switch value := raw.(type) {
	case int:
		return value
	case int64:
		return int(value)
	case float64:
		return int(value)
	default:
		return 0
	}
}

func intValue(raw interface{}) int {
	return intFromAny(raw)
}

func detailInt(details map[string]interface{}, key string) int {
	if details == nil {
		return 0
	}
	return intValue(details[key])
}

func decodeResultData(raw interface{}, out interface{}) error {
	if raw == nil {
		return nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(encoded, out)
}
