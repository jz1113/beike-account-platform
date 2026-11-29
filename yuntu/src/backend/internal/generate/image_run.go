package generate

import (
	"context"
	"encoding/json"
	"time"

	"beike.local/cloud/src/backend/internal/common/logging"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
)

func imageReferences(payload map[string]json.RawMessage) []string {
	seen := map[string]struct{}{}
	var out []string
	add := func(value string) {
		value = gateway.NormalizeImageRef(value)
		if value == "" {
			return
		}
		if _, ok := seen[value]; ok {
			return
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	// Workshop reference numbers are explicit: preserve slots even when images repeat.
	if _, exists := payload["compositionReferenceImages"]; exists {
		ordered := []string{}
		for _, key := range []string{"productReferenceImages", "compositionReferenceImages"} {
			var items []string
			_ = json.Unmarshal(payload[key], &items)
			for _, item := range items {
				if value := gateway.NormalizeImageRef(item); value != "" {
					ordered = append(ordered, value)
				}
			}
		}
		if face := gateway.NormalizeImageRef(gateway.RawString(payload, "anchorFaceImageUrl")); face != "" {
			ordered = append(ordered, face)
		}
		return ordered
	}
	for _, key := range []string{"productImageUrl", "referenceImageUrl", "anchorFaceImageUrl", "sceneAnchorImageUrl", "image"} {
		add(gateway.RawString(payload, key))
	}
	for _, key := range []string{"images", "referenceImages", "productReferenceImages", "image"} {
		var items []json.RawMessage
		if json.Unmarshal(payload[key], &items) != nil {
			continue
		}
		for _, item := range items {
			var text string
			if json.Unmarshal(item, &text) == nil {
				add(text)
			}
		}
	}
	return out
}

func settleImageReceipt(parent context.Context, cfg config.Config, recordID string, patch imageTaskDraft) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
	defer cancel()
	db, err := openTaskDB(cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	return settleImageSubmission(ctx, db, recordID, patch)
}

func failImageSubmission(parent context.Context, cfg config.Config, recordID, reason string) {
	if err := settleImageReceipt(parent, cfg, recordID, imageTaskDraft{Status: "FAILURE", FailReason: reason}); err != nil {
		logging.From(parent).WarnContext(parent, "generate.image_rejection_write_failed", "record_id", recordID)
	}
}

func unknownImageSubmission(parent context.Context, cfg config.Config, recordID, taskID, reason string) {
	if err := settleImageReceipt(parent, cfg, recordID, imageTaskDraft{Status: "SUBMISSION_UNKNOWN", TaskID: taskID, FailReason: reason}); err != nil {
		logging.From(parent).WarnContext(parent, "generate.image_unknown_write_failed", "record_id", recordID)
	}
}

func referenceCount(payload map[string]json.RawMessage) int {
	return len(imageReferences(payload))
}
