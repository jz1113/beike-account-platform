package gateway

import (
	"encoding/json"
	"net/url"
	"strings"
)

func RawString(payload map[string]json.RawMessage, key string) string {
	var value string
	if json.Unmarshal(payload[key], &value) != nil {
		return ""
	}
	return strings.TrimSpace(value)
}

func FirstString(data map[string]any, keys ...string) string {
	for _, key := range keys {
		if text, ok := data[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	return ""
}

func HTTPSMediaURL(value any) string {
	raw, _ := value.(string)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return ""
	}
	return raw
}

func RawBool(payload map[string]json.RawMessage, key string) bool {
	var value bool
	if json.Unmarshal(payload[key], &value) != nil {
		return false
	}
	return value
}
