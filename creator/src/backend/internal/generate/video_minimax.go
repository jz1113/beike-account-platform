package generate

import (
	"context"

	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/platform/storage"
)

// Keep canonical content while preparing local references, then map the actual
// wire protocol once the selected host is known. Comfly's published H3 API is
// multipart; its JSON endpoint is documented as not yet open.

func prepareMinimaxH3Media(ctx context.Context, root string, body map[string]any, workspace string, production bool, cfg *storage.ObjectConfig) error {
	return gateway.PrepareMinimaxH3Media(ctx, body, workspace, production, func(ref string) (string, error) {
		if cfg == nil {
			return "", gateway.MediaPrepareError{Message: "当前未配置对象存储，H3 参考视频需要公网可访问链接，请先完成对象存储配置"}
		}
		return uploadVideoReference(ctx, ref, workspace, production, *cfg)
	}, func(ref string) (string, error) {
		return resolveWanAudioRef(ctx, root, ref, workspace, production, cfg)
	})
}
