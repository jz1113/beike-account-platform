package assistant

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

func requestFingerprint(payload map[string]json.RawMessage, baseURL, _ string) string {
	var input any
	body, _ := json.Marshal(payload)
	_ = json.Unmarshal(body, &input)
	object, _ := input.(map[string]any)
	if object == nil {
		object = map[string]any{}
	}
	delete(object, "turnId")
	delete(object, "customApiKey")
	// Do not bind idempotency fingerprint to the API key so fixing an invalid key can retry safely.
	sum := sha256.Sum256([]byte(canonicalJSON(map[string]any{"input": object, "credentials": map[string]any{"baseUrl": baseURL}})))
	return hex.EncodeToString(sum[:])
}

func canonicalJSON(value any) string {
	body, _ := json.Marshal(stableValue(value))
	return string(body)
}
