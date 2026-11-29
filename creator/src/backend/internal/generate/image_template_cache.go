package generate

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"sync"

	"beike.local/cloud/src/backend/internal/gateway"
)

func imageProtocolName(payload map[string]json.RawMessage, header string) string {
	name := gateway.RawString(payload, "customProtocol")
	if name == "" {
		name = strings.TrimSpace(header)
	}
	return name
}

func imageRequestTemplate(payload map[string]json.RawMessage) json.RawMessage {
	raw := payload["requestTemplate"]
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	return raw
}

var (
	imageRequestTemplates      sync.Map
	imageRequestTemplatesOrder boundedSyncOrder
)

func rememberImageTemplate(recordID string, raw json.RawMessage) {
	if recordID == "" || len(raw) == 0 || string(raw) == "null" {
		return
	}
	storeBoundedSyncMap(&imageRequestTemplates, &imageRequestTemplatesOrder, maxImageTemplateCacheEntries, recordID, append(json.RawMessage(nil), raw...))
}

// Older clients send JSON directly. UTF-8 templates use an ASCII envelope for
// Fetch headers. Route and submission fingerprints always consume the original JSON.
func requestTemplateHeader(header string) string {
	encoded, ok := strings.CutPrefix(header, "base64.")
	if !ok {
		return header
	}
	if len(encoded) > base64.StdEncoding.EncodedLen(gateway.ImageTemplateMaxBytes) {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(raw) > gateway.ImageTemplateMaxBytes {
		return ""
	}
	return string(raw)
}

func imageTemplateForPoll(recordID, header string) json.RawMessage {
	header = strings.TrimSpace(header)
	if header != "" && header != "null" {
		return json.RawMessage(requestTemplateHeader(header))
	}
	value, ok := imageRequestTemplates.Load(recordID)
	if !ok {
		return nil
	}
	raw, _ := value.(json.RawMessage)
	return raw
}
