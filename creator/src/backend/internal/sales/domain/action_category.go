package domain

import (
	"encoding/json"
	"strings"
)

func ParseActionCategoryIDs(raw string) ([]string, string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "[]" {
		return []string{}, ""
	}
	var list []string
	if err := json.Unmarshal([]byte(trimmed), &list); err == nil {
		out := make([]string, 0, len(list))
		for _, item := range list {
			id := strings.TrimSpace(item)
			if id != "" {
				out = append(out, id)
			}
		}
		if len(out) > 0 {
			return out, out[0]
		}
		return []string{}, ""
	}
	return []string{trimmed}, trimmed
}
