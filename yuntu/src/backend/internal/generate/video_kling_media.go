package generate

import (
	"context"

	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/platform/storage"
)

func prepareKlingMedia(ctx context.Context, body map[string]any, workspace string, production bool, storeCfg *storage.ObjectConfig) error {
	return gateway.PrepareKlingMedia(ctx, body, workspace, production, func(ref string) (string, error) {
		if storeCfg == nil {
			return "", gateway.MediaPrepareError{Message: "可灵参考视频需要公网链接，请先在设置中配置对象存储"}
		}
		return uploadVideoReference(ctx, ref, workspace, production, *storeCfg)
	})
}
