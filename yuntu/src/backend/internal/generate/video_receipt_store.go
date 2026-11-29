package generate

import (
	"context"

	dbgenerate "beike.local/cloud/src/backend/internal/platform/database/generate"
)

type videoReceiptBinding = dbgenerate.VideoReceiptBinding

func (s generationStore) bindVideoReceipt(ctx context.Context, binding videoReceiptBinding) (bool, error) {
	return dbgenerate.BindUnconfirmedVideo(ctx, s.db, binding)
}

func (s generationStore) unconfirmedVideoRoute(ctx context.Context, workspace, key string) (string, string, error) {
	return dbgenerate.UnconfirmedVideoRoute(ctx, s.db, workspace, key)
}

func (s generationStore) completedH3Video(ctx context.Context, workspace, recordID, taskID string) (string, error) {
	return dbgenerate.CompletedH3Video(ctx, s.db, workspace, recordID, taskID)
}
