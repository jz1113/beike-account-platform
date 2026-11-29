package generate

import (
	"context"
	"strings"
	"sync"

	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/platform/storage"
)

func prepareSeedanceMedia(ctx context.Context, root, base, apiKey string, body map[string]any, workspace string, production bool, storeCfg *storage.ObjectConfig, model string) error {
	scope := seedanceAssetScope{base: base, apiKey: apiKey, model: model, workspace: workspace}
	scope.preferSourceURL = seedanceUsesSourceURL(base, scope.model)
	return gateway.PrepareSeedanceContent(body, func(ref string, index int) (string, error) {
		return resolveSeedanceImageRef(ctx, scope, ref, index, workspace, production, storeCfg)
	}, func(ref string) (string, error) {
		return resolveSeedanceVideoRef(ctx, scope, ref, workspace, production, storeCfg)
	}, func(ref string) (string, error) {
		return resolveSeedanceAudioRef(ctx, root, scope, ref, workspace, production, storeCfg)
	})
}

func resolveSeedanceImageRef(ctx context.Context, scope seedanceAssetScope, raw string, index int, workspace string, production bool, storeCfg *storage.ObjectConfig) (string, error) {
	ref := gateway.LocalEditStorageReference(gateway.NormalizeImageRef(raw))
	if cached, err := reuseSeedanceCachedURI(ctx, scope, "Image", ref); cached != "" || err != nil {
		if err != nil {
			return "", err
		}
		return scope.mediaURI(cached, ref), nil
	}
	lower := strings.ToLower(ref)
	if strings.HasPrefix(lower, "asset://") {
		return gateway.EnsureSeedanceAssetActive(ctx, scope.base, scope.apiKey, strings.TrimSpace(ref[len("asset://"):]), "Image")
	}
	if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") {
		if assetURI, err := registerSeedanceAsset(ctx, scope, ref, "Image"); err != nil {
			return "", err
		} else if assetURI != "" {
			return scope.mediaURI(assetURI, ref), nil
		}
	}
	if storeCfg != nil && (strings.HasPrefix(lower, "data:image/") || strings.HasPrefix(ref, "/storage/")) {
		uploaded, err := uploadSeedanceLocalImage(ctx, ref, index, workspace, production, *storeCfg)
		if err == nil && uploaded != "" {
			if assetURI, assetErr := registerSeedanceAsset(ctx, scope, uploaded, "Image"); assetErr != nil {
				return "", assetErr
			} else if assetURI != "" {
				if strings.HasPrefix(ref, "/storage/") {
					storeSeedanceCachedURI(scope, "Image", ref, assetURI)
				}
				return scope.mediaURI(assetURI, uploaded), nil
			}
			return uploaded, nil
		}
	}
	converted, err := gateway.DashscopeImageRef(ctx, ref, index, workspace, production)
	if err != nil {
		return "", err
	}
	if converted == "" {
		return "", gateway.MediaPrepareError{Message: "参考图地址为空"}
	}
	return converted, nil
}

func resolveSeedanceVideoRef(ctx context.Context, scope seedanceAssetScope, raw, workspace string, production bool, storeCfg *storage.ObjectConfig) (string, error) {
	ref := gateway.LocalEditStorageReference(gateway.NormalizeImageRef(raw))
	if cached, err := reuseSeedanceCachedURI(ctx, scope, "Video", ref); cached != "" || err != nil {
		if err != nil {
			return "", err
		}
		return scope.mediaURI(cached, ref), nil
	}
	origRef := ref
	lower := strings.ToLower(ref)
	if strings.HasPrefix(lower, "asset://") {
		return gateway.EnsureSeedanceAssetActive(ctx, scope.base, scope.apiKey, strings.TrimSpace(ref[len("asset://"):]), "Video")
	}
	if strings.HasPrefix(ref, "/storage/") {
		if storeCfg == nil {
			return "", gateway.MediaPrepareError{Message: "当前未配置对象存储（OSS/R2/COS/S3）。Seedance 参考视频需要公网可访问链接，请在【设置 -> 对象存储】中完成配置后重试。"}
		}
		uploaded, err := uploadVideoReference(ctx, ref, workspace, production, *storeCfg)
		if err != nil {
			return "", err
		}
		ref = uploaded
	} else if !strings.HasPrefix(lower, "https://") && !strings.HasPrefix(lower, "http://") {
		return "", gateway.MediaPrepareError{Message: "参考视频需要公网可访问链接或 asset:// 素材标识"}
	}
	assetURI, err := registerSeedanceAsset(ctx, scope, ref, "Video")
	if err != nil {
		return "", err
	}
	if assetURI != "" {
		if strings.HasPrefix(origRef, "/storage/") {
			storeSeedanceCachedURI(scope, "Video", origRef, assetURI)
		}
		return scope.mediaURI(assetURI, ref), nil
	}
	return ref, nil
}

func registerSeedanceAsset(ctx context.Context, scope seedanceAssetScope, mediaURL, assetType string) (string, error) {
	uri, err := gateway.RegisterSeedanceAsset(ctx, scope.base, scope.apiKey, mediaURL, assetType)
	if err == nil && uri != "" {
		storeSeedanceCachedURI(scope, assetType, mediaURL, uri)
	}
	return uri, err
}

var (
	seedanceAssetCache      sync.Map
	seedanceAssetCacheOrder boundedSyncOrder
)
