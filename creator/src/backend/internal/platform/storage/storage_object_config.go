package storage

import (
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/network"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func ResolveObjectConfig(runtime config.Config, custom map[string]any) *ObjectConfig {
	cfg, err := ResolveObjectConfigChecked(runtime, custom)
	if err != nil || cfg == nil || cfg.AccessKeyID == "" || cfg.SecretAccessKey == "" || cfg.BucketName == "" {
		return nil
	}
	return cfg
}

// ResolveObjectConfigChecked 保留启用状态，供上传入口区分本地模式和对象存储配置错误。
func ResolveObjectConfigChecked(runtime config.Config, custom map[string]any) (*ObjectConfig, error) {
	envString := func(key, fallback string) string {
		if val := strings.TrimSpace(runtime.Environment(key)); val != "" {
			return val
		}
		return fallback
	}
	envBool := func(key string, fallback bool) bool {
		switch strings.ToLower(envString(key, "")) {
		case "true", "1":
			return true
		case "false", "0":
			return false
		default:
			return fallback
		}
	}
	var cfg *ObjectConfig
	if custom != nil {
		// 客户端显式传入自定义对象存储配置时，从干净默认配置构建，禁止复用服务端环境变量或企业默认密钥。
		cfg = &ObjectConfig{
			Enabled:         true,
			PersistResults:  false,
			Provider:        "oss",
			Region:          "auto",
			ApiPrefix:       "seedance/",
			MaterialsPrefix: "canvas-materials/",
			Zone:            "z2",
		}
		applyCustomObjectMap(cfg, custom)
	} else {
		defaultProvider := "oss"
		if envString("TOS_BUCKET_NAME", envString("TOS_BUCKET", envString("TOS_ENDPOINT", ""))) != "" {
			defaultProvider = "tos"
		}
		cfg = &ObjectConfig{
			Enabled:         envBool("STORAGE_ENABLED", true),
			PersistResults:  envBool("STORAGE_PERSIST_RESULTS", false),
			Provider:        envString("STORAGE_PROVIDER", defaultProvider),
			AccountID:       envString("R2_ACCOUNT_ID", envString("CLOUDFLARE_ACCOUNT_ID", "")),
			Endpoint:        envString("TOS_ENDPOINT", envString("S3_ENDPOINT", "")),
			AccessKeyID:     envString("TOS_ACCESS_KEY_ID", envString("TOS_ACCESS_KEY", envString("S3_ACCESS_KEY_ID", envString("R2_ACCESS_KEY_ID", "")))),
			SecretAccessKey: envString("TOS_SECRET_ACCESS_KEY", envString("TOS_SECRET_KEY", envString("S3_SECRET_ACCESS_KEY", envString("R2_SECRET_ACCESS_KEY", "")))),
			BucketName:      envString("TOS_BUCKET_NAME", envString("TOS_BUCKET", envString("S3_BUCKET_NAME", envString("S3_BUCKET", envString("R2_BUCKET_NAME", ""))))),
			PublicDomain:    envString("TOS_PUBLIC_DOMAIN", envString("S3_PUBLIC_DOMAIN", envString("R2_PUBLIC_DOMAIN", ""))),
			Region:          envString("TOS_REGION", envString("S3_REGION", "auto")),
			ApiPrefix:       envString("STORAGE_API_PREFIX", "seedance/"),
			MaterialsPrefix: envString("STORAGE_MATERIALS_PREFIX", "canvas-materials/"),
			CloudName:       envString("CLOUDINARY_CLOUD_NAME", ""),
			Zone:            envString("QINIU_ZONE", "z2"),
		}
		if sb, ok := runtime.Enterprise.(config.EnterpriseStorageBridge); ok && sb != nil {
			if hostCfg := sb.ResolveEnterpriseObjectStorage(context.Background()); hostCfg != nil {
				applyCustomObjectMap(cfg, hostCfg)
			}
		}
	}

	if cfg.Provider == "r2" && cfg.AccountID != "" && cfg.Endpoint == "" {
		cfg.Endpoint = fmt.Sprintf("https://%s.r2.cloudflarestorage.com", cfg.AccountID)
	}
	if cfg.Endpoint != "" {
		endpoint := cfg.Endpoint
		if !strings.Contains(endpoint, "://") {
			endpoint = "https://" + endpoint
		}
		if !network.CustomEndpointAllowed(endpoint, runtime.Production()) {
			return cfg, errors.New("对象存储 Endpoint 不符合安全规范")
		}
	}
	if cfg.Provider == "tos" && (cfg.Endpoint != "" || (cfg.Region != "" && !strings.EqualFold(cfg.Region, "auto"))) {
		if s3Ep, _, normRegion, epErr := ResolveTOSEndpoints(cfg.Endpoint, cfg.BucketName, cfg.Region); epErr == nil {
			cfg.Endpoint = s3Ep
			cfg.Region = normRegion
		}
	}
	if cfg.Provider == "qiniu" && (cfg.Endpoint == "" || !isQiniuEndpointURL(cfg.Endpoint)) {
		cfg.Endpoint = QiniuZoneEndpoint(cfg.Zone)
	}

	// 已移除 Cloudinary 免费图床方案，历史残余配置不再启用。
	if cfg.Provider == "cloudinary" {
		return nil, nil
	}
	return cfg, nil
}

func applyCustomObjectMap(cfg *ObjectConfig, custom map[string]any) {
	if v, ok := custom["enabled"].(bool); ok {
		cfg.Enabled = v
	}
	if v, ok := custom["persistResults"].(bool); ok {
		cfg.PersistResults = v
	}
	if v, ok := custom["provider"].(string); ok && v != "" {
		cfg.Provider = v
	}
	if v, ok := custom["accountId"].(string); ok && v != "" {
		cfg.AccountID = strings.TrimSpace(v)
	}
	if v, ok := custom["endpoint"].(string); ok && v != "" {
		cfg.Endpoint = strings.TrimSpace(v)
	}
	if v, ok := custom["accessKeyId"].(string); ok && v != "" {
		cfg.AccessKeyID = strings.TrimSpace(v)
	}
	if v, ok := custom["secretAccessKey"].(string); ok && v != "" {
		cfg.SecretAccessKey = strings.TrimSpace(v)
	}
	if v, ok := custom["bucketName"].(string); ok && v != "" {
		cfg.BucketName = strings.TrimSpace(v)
	}
	if v, ok := custom["publicDomain"].(string); ok && v != "" {
		cfg.PublicDomain = strings.TrimSpace(v)
	}
	if v, ok := custom["region"].(string); ok && v != "" {
		cfg.Region = strings.TrimSpace(v)
	}
	if v, ok := custom["apiPrefix"].(string); ok && v != "" {
		cfg.ApiPrefix = strings.TrimSpace(v)
	}
	if v, ok := custom["materialsPrefix"].(string); ok && v != "" {
		cfg.MaterialsPrefix = strings.TrimSpace(v)
	}
	if v, ok := custom["cloudName"].(string); ok && v != "" {
		cfg.CloudName = strings.TrimSpace(v)
	}
	if v, ok := custom["zone"].(string); ok && v != "" {
		cfg.Zone = strings.TrimSpace(v)
	}
}

func isMaterialCategory(category string) bool {
	if category == "assets" || category == "materials" || strings.HasPrefix(category, "canvas-materials") {
		return true
	}
	switch category {
	case "canvas-library", "canvas-storyboards", "canvas-scenes", "scene-assets", "canvas-showcase":
		return true
	default:
		return false
	}
}

func ObjectKeyWithConfig(config ObjectConfig, category, ext, filename string) string {
	isMaterial := isMaterialCategory(category)

	var rootPrefix string
	var subFolder string

	if isMaterial {
		rootPrefix = strings.Trim(config.MaterialsPrefix, "/")
		if rootPrefix == "" {
			rootPrefix = "canvas-materials"
		}
		if strings.Contains(category, "video") {
			subFolder = "videos"
		} else if strings.Contains(category, "thumb") {
			subFolder = "thumbnails"
		} else {
			subFolder = "images"
		}
	} else {
		rootPrefix = strings.Trim(config.ApiPrefix, "/")
		if rootPrefix == "" {
			rootPrefix = "seedance"
		}
		subFolder = category
	}

	cleanExt := strings.TrimPrefix(ext, ".")
	if cleanExt == "" {
		cleanExt = "png"
	}

	now := time.Now()
	yearMonth := fmt.Sprintf("%d%02d", now.Year(), now.Month())

	if filename != "" {
		clean := filepath.Base(filename)
		if clean != "." && clean != "/" && clean != "\\" {
			if subFolder != "" {
				return fmt.Sprintf("%s/%s/%s/%s", rootPrefix, subFolder, yearMonth, clean)
			}
			return fmt.Sprintf("%s/%s/%s", rootPrefix, yearMonth, clean)
		}
	}

	randomSuffix := randomHex(3)
	prefixTag := "item"
	if isMaterial {
		prefixTag = "mat"
	} else if strings.Contains(category, "video") {
		prefixTag = "vid"
	} else if strings.Contains(category, "image") {
		prefixTag = "img"
	}

	name := fmt.Sprintf("%s_%d_%s.%s", prefixTag, now.UnixMilli(), randomSuffix, cleanExt)
	if subFolder != "" {
		return fmt.Sprintf("%s/%s/%s/%s", rootPrefix, subFolder, yearMonth, name)
	}
	return fmt.Sprintf("%s/%s/%s", rootPrefix, yearMonth, name)
}

func randomHex(bytesLen int) string {
	b := make([]byte, bytesLen)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())[:bytesLen*2]
	}
	return hex.EncodeToString(b)
}

func WorkspaceKey(rel, workspace string) string {
	prefix := workspace
	clean := strings.TrimPrefix(rel, "/")
	if clean == prefix || strings.HasPrefix(clean, prefix+"/") {
		return clean
	}
	return prefix + "/" + clean
}

func WorkspaceRel(rel, workspace string, legacy bool) bool {
	clean := strings.TrimPrefix(rel, "/")
	if clean == workspace || strings.HasPrefix(clean, workspace+"/") {
		return true
	}
	if legacy && workspace == "local" {
		parts := strings.Split(clean, "/")
		if len(parts) > 0 {
			first := parts[0]
			if hex64Regex.MatchString(first) || first == "official" || first == "legacy" {
				return false
			}
			return true
		}
	}
	return false
}

func AlreadyPermanent(rawURL, publicDomain string) bool {
	if rawURL == "" {
		return false
	}
	if strings.HasPrefix(rawURL, "/storage/") {
		return true
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return false
	}
	query := parsed.Query()
	for k := range query {
		if tempQueryKeys[strings.ToLower(k)] {
			return false
		}
	}
	if publicDomain != "" {
		if base, err := url.Parse(publicDomain); err == nil {
			if parsed.Host == base.Host {
				return true
			}
		}
	}
	for _, suffix := range permanentSuffixes {
		if parsed.Host == suffix || strings.HasSuffix(parsed.Host, "."+suffix) {
			return true
		}
	}
	return false
}

func ResolveRoot() string {
	return (config.Config{}).StorageRoot()
}

type localRootKey struct{}

func WithLocalRoot(ctx context.Context, root string) context.Context {
	return context.WithValue(ctx, localRootKey{}, root)
}

// LocalRoot uses the startup-resolved media path for requests and queued work.
func LocalRoot(ctx context.Context) string {
	if root, ok := ctx.Value(localRootKey{}).(string); ok && root != "" {
		return root
	}
	return ResolveRoot()
}

func SafeWithin(root, rel string) string {
	if rel == "" || strings.Contains(rel, "..") {
		return ""
	}
	for _, c := range rel {
		if c < 32 {
			return ""
		}
	}
	cleanRel := filepath.Clean(rel)
	if filepath.IsAbs(cleanRel) || (len(cleanRel) > 1 && cleanRel[1] == ':') {
		return ""
	}
	abs := filepath.Join(root, cleanRel)
	realRoot, err := filepath.Abs(root)
	if err != nil {
		realRoot = root
	}
	realAbs, err := filepath.Abs(abs)
	if err != nil {
		return ""
	}
	if !strings.HasPrefix(realAbs, realRoot+string(filepath.Separator)) && realAbs != realRoot {
		return ""
	}
	return realAbs
}

func StoredFileAt(storageRoot, rel string) string {
	roots := []string{storageRoot}
	cwd, err := os.Getwd()
	if err == nil {
		roots = append(roots, filepath.Join(cwd, ".azhuo_storage"))
	}
	for _, root := range roots {
		candidate := SafeWithin(root, rel)
		if candidate != "" {
			if stat, err := os.Stat(candidate); err == nil && !stat.IsDir() {
				return candidate
			}
		}
	}
	return ""
}
