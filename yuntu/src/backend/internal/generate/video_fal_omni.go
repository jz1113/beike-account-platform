package generate

import (
	"context"

	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/platform/storage"
)

func prepareVideoURLMedia(ctx context.Context, body map[string]any, workspace string, production bool, storeCfg *storage.ObjectConfig) error {
	return gateway.PrepareVideoURLMedia(ctx, body, workspace, production, func(ref string) (string, error) {
		if storeCfg == nil {
			return "", gateway.MediaPrepareError{Message: "参考视频需要公网地址，工作区视频请先配置对象存储"}
		}
		return uploadVideoReference(ctx, ref, workspace, production, *storeCfg)
	})
}
