package sessions

import (
	"strings"
)

func sanitizeAttachment(value any) map[string]any {
	file, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	kind, _ := file["type"].(string)
	if kind != "video" && kind != "document" {
		kind = "image"
	}
	persistable := func(key string) string {
		text, _ := file[key].(string)
		if text == "" || strings.HasPrefix(text, "data:") || strings.HasPrefix(text, "blob:") {
			return ""
		}
		return text
	}
	if kind == "document" {
		text, _ := file["extractedText"].(string)
		name, _ := file["name"].(string)
		if text == "" && name == "" {
			return nil
		}
		return map[string]any{"type": "document", "name": name, "extractedText": text, "url": ""}
	}
	url := persistable("url")
	thumb := persistable("thumbnailUrl")
	if kind == "image" && url == "" {
		return nil
	}
	if kind == "video" && url == "" && thumb == "" {
		return nil
	}
	cleaned := map[string]any{"type": kind, "url": url}
	if name, ok := file["name"].(string); ok && name != "" && utf16Length(name) <= 1024 {
		cleaned["name"] = name
	}
	if mention, ok := file["mentionName"].(string); ok && len(mention) <= 32 {
		cleaned["mentionName"] = mention
	}
	if thumb != "" {
		cleaned["thumbnailUrl"] = thumb
	}
	return cleaned
}
