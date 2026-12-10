package generate

import (
	"context"
	"errors"

	"beike.local/cloud/src/backend/internal/gateway"

	"beike.local/cloud/src/backend/internal/platform/storage"
)

func prepareViduAudioReferences(ctx context.Context, root string, body map[string]any, workspace string, production bool, cfg *storage.ObjectConfig) error {
	return gateway.PrepareViduAudioReferences(body, func(ref string) (string, error) {
		if cfg == nil {
			return "", gateway.MediaPrepareError{Message: "当前未配置对象存储，Vidu 参考音频需要公网可访问链接，请先完成对象存储配置"}
		}
		path, err := localReferenceAudioPath(ctx, ref, workspace, production)
		if err != nil {
			return "", err
		}
		data, err := prepareLocalViduReferenceAudio(ctx, root, path)
		if err != nil {
			return "", err
		}
		key := storage.ObjectKeyWithConfig(*cfg, "refs", "mp3", "")
		if err := storage.Objects.Put(ctx, *cfg, key, "audio/mpeg", data); err != nil {
			return "", gateway.MediaPrepareError{Message: "对象存储上传参考音频失败，请检查存储配置"}
		}
		ref, err = storage.ReferenceObjectURL(ctx, *cfg, key)
		if err != nil {
			return "", gateway.MediaPrepareError{Message: "参考音频已上传，但无法生成访问链接，请检查存储配置"}
		}
		return ref, nil
	})
}

// Vidu accepts MP3 only; preserve the voice-library original and its timing.
func prepareLocalViduReferenceAudio(ctx context.Context, root, path string) ([]byte, error) {
	converted, _, _, err := transcodeReferenceAudio(ctx, root, path, "mp3", 0)
	return converted, err
}

func prepareWanMedia(ctx context.Context, root string, body map[string]any, workspace string, production bool, storeCfg *storage.ObjectConfig) error {
	return prepareWanMediaForBase(ctx, root, "", body, workspace, production, storeCfg)
}

func prepareWanMediaForBase(ctx context.Context, root, base string, body map[string]any, workspace string, production bool, storeCfg *storage.ObjectConfig) error {
	uploadImage := func(ref string, index int) (string, error) {
		if storeCfg == nil {
			return "", gateway.MediaPrepareError{Message: "当前未配置对象存储（OSS/TOS/R2/七牛云）。千问创作开放平台参考图需要公网可访问链接，请在【设置 -> 对象存储】中完成配置或直接使用公网图片链接。"}
		}
		uploaded, err := uploadSeedanceLocalImage(ctx, ref, index, workspace, production, *storeCfg)
		if err != nil {
			var prepare gateway.MediaPrepareError
			if errors.As(err, &prepare) {
				return "", err
			}
			return "", gateway.MediaPrepareError{Message: "对象存储上传参考图失败，请检查存储配置"}
		}
		return uploaded, nil
	}
	return gateway.PrepareWanMedia(ctx, base, body, workspace, production, uploadImage, func(ref string) (string, error) {
		if storeCfg == nil {
			return "", gateway.MediaPrepareError{Message: "当前未配置对象存储（OSS/R2/COS/S3）。万相参考视频需要公网可访问链接，请在【设置 -> 对象存储】中完成配置后重试。"}
		}
		return uploadVideoReference(ctx, ref, workspace, production, *storeCfg)
	}, func(ref string) (string, error) {
		return resolveWanAudioRef(ctx, root, ref, workspace, production, storeCfg)
	})
}
