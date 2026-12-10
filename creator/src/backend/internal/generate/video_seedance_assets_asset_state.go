package generate

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/platform/storage"
)

type seedanceAssetScope struct {
	base, apiKey, model, workspace string
	preferSourceURL                bool
}

func seedanceUsesSourceURL(base, model string) bool {
	parsed, err := url.Parse(gateway.NormalizeGatewayBaseURL(base))
	return err == nil && gateway.Seedance25(model) && gateway.IsComflyRootOrAIHost(parsed.Hostname())
}

func (scope seedanceAssetScope) mediaURI(assetURI, source string) string {
	if scope.preferSourceURL && (strings.HasPrefix(source, "https://") || strings.HasPrefix(source, "http://")) {
		// Comfly's asset API has no model selector. Keep its compliance check, but
		// let 2.5 ingest the source in the account selected for that generation.
		return source
	}
	return assetURI
}

func seedanceCacheKey(scope seedanceAssetScope, assetType, ref string) [32]byte {
	// Neither credentials nor signed source URLs belong in cache keys as plaintext.
	encoded, _ := json.Marshal([]string{
		strings.TrimRight(gateway.NormalizeGatewayBaseURL(scope.base), "/"),
		scope.apiKey, scope.model, scope.workspace, assetType, strings.TrimSpace(ref),
	})
	return sha256.Sum256(encoded)
}

func loadSeedanceCachedURI(scope seedanceAssetScope, assetType, ref string) string {
	if cached, ok := seedanceAssetCache.Load(seedanceCacheKey(scope, assetType, ref)); ok {
		text, _ := cached.(string)
		return text
	}
	return ""
}

func storeSeedanceCachedURI(scope seedanceAssetScope, assetType, ref, uri string) {
	if strings.TrimSpace(ref) != "" && strings.TrimSpace(uri) != "" {
		storeBoundedSyncMap(&seedanceAssetCache, &seedanceAssetCacheOrder, maxSeedanceAssetCacheEntries, seedanceCacheKey(scope, assetType, ref), uri)
	}
}

func reuseSeedanceCachedURI(ctx context.Context, scope seedanceAssetScope, assetType, ref string) (string, error) {
	if scope.preferSourceURL && strings.HasPrefix(ref, "/storage/") {
		// A source URL for a private local file must be freshly signed/uploaded;
		// the cached asset ID alone cannot be used as its transport address.
		return "", nil
	}
	cached := loadSeedanceCachedURI(scope, assetType, ref)
	if cached == "" {
		return "", nil
	}
	uri, err := gateway.EnsureSeedanceAssetActive(ctx, scope.base, scope.apiKey, cached, assetType)
	if errors.Is(err, gateway.ErrSeedanceAssetUnavailable) || errors.Is(err, gateway.ErrSeedanceAssetQueryUnsupported) {
		// The caller still has the original source and can register it again before
		// the one paid generation request. Never retry a generation automatically.
		seedanceAssetCache.CompareAndDelete(seedanceCacheKey(scope, assetType, ref), cached)
		return "", nil
	}
	return uri, err
}

func resolveVideoStorageConfig(runtime config.Config, r *http.Request, payload map[string]json.RawMessage) *storage.ObjectConfig {
	var ctx context.Context
	if r != nil {
		ctx = r.Context()
	}
	if !allowCustomStorageConfig(ctx, runtime, r) {
		return storage.ResolveObjectConfig(runtime, nil)
	}
	if r != nil {
		if cfg := storage.ResolveObjectConfig(runtime, storageConfigHeader(r)); cfg != nil {
			return cfg
		}
	}
	return videoPayloadStorageConfig(runtime, payload)
}

func videoPayloadStorageConfig(runtime config.Config, payload map[string]json.RawMessage) *storage.ObjectConfig {
	if raw, ok := payload["storageConfig"]; ok {
		var custom map[string]any
		if json.Unmarshal(raw, &custom) == nil {
			if cfg := storage.ResolveObjectConfig(runtime, custom); cfg != nil {
				return cfg
			}
		}
	}
	return storage.ResolveObjectConfig(runtime, nil)
}

func uploadSeedanceLocalImage(ctx context.Context, ref string, index int, workspace string, production bool, cfg storage.ObjectConfig) (string, error) {
	file, err := gateway.LoadEditImage(ctx, ref, index, workspace, production)
	if err != nil {
		return "", err
	}
	key := storage.ObjectKeyWithConfig(cfg, "refs", extension(file.MIME, file.Filename), "")
	if err := storage.Objects.Put(ctx, cfg, key, file.MIME, file.Data); err != nil {
		return "", err
	}
	return storage.ReferenceObjectURL(ctx, cfg, key)
}

func uploadVideoReference(ctx context.Context, ref, workspace string, production bool, cfg storage.ObjectConfig) (string, error) {
	path, err := gateway.WorkspaceReferencePath(ctx, ref, workspace, production)
	if err != nil {
		return "", err
	}
	handle, err := os.Open(path)
	if err != nil {
		return "", gateway.MediaPrepareError{Message: "本地参考视频不存在"}
	}
	defer handle.Close()
	body, err := io.ReadAll(io.LimitReader(handle, 32<<20+1))
	if err != nil || len(body) == 0 || len(body) > 32<<20 {
		return "", gateway.MediaPrepareError{Message: "参考视频为空或超过 32MB"}
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	if ext == "" {
		ext = "mp4"
	}
	mimeType := "video/mp4"
	switch ext {
	case "mov":
		mimeType = "video/quicktime"
	case "webm":
		mimeType = "video/webm"
	}
	key := storage.ObjectKeyWithConfig(cfg, "refs", ext, "")
	if err := storage.Objects.Put(ctx, cfg, key, mimeType, body); err != nil {
		return "", gateway.MediaPrepareError{Message: "对象存储上传参考视频失败，请检查存储配置"}
	}
	signed, err := storage.ReferenceObjectURL(ctx, cfg, key)
	if err != nil {
		return "", gateway.MediaPrepareError{Message: "参考视频已上传，但无法生成访问链接，请检查存储配置"}
	}
	return signed, nil
}
