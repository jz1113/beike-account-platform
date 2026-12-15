package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	yuntuembed "beike.local/cloud/src/backend/embed"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

func envStringOrFallback(key, fallback string) string {
	if val := strings.TrimSpace(os.Getenv(key)); val != "" {
		return val
	}
	return fallback
}

func envBoolOrFallback(key string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "true", "1":
		return true
	case "false", "0":
		return false
	default:
		return fallback
	}
}

func firstNonEmptyEnv(keys ...string) string {
	for _, k := range keys {
		if val := strings.TrimSpace(os.Getenv(k)); val != "" {
			return val
		}
	}
	return ""
}

func isProductionRuntime() bool {
	mode := strings.ToLower(firstNonEmptyEnv("BEIKE_ENV", "APP_ENV", "NODE_ENV"))
	return mode == "production"
}

func (s *Server) storageProbeHTTPClient() *http.Client {
	if s != nil && s.storageProbeClient != nil {
		return s.storageProbeClient
	}
	return nil
}

// ResolveEffectiveStorageConfig 按「服务端数据库配置 -> 环境变量(.env)」优先级解析平台当前生效的对象存储配置。
func (s *Server) ResolveEffectiveStorageConfig() (obj yuntuembed.ObjectStorageConfig, jdPrefix string, configured bool, source string) {
	jdPrefix = envStringOrFallback("STORAGE_JD_PREFIX", "产出图文内容/")
	obj = yuntuembed.ObjectStorageConfig{
		Provider:        "tos",
		Region:          "cn-beijing",
		ApiPrefix:       envStringOrFallback("STORAGE_API_PREFIX", "seedance/"),
		MaterialsPrefix: envStringOrFallback("STORAGE_MATERIALS_PREFIX", "canvas-materials/"),
		Zone:            envStringOrFallback("QINIU_ZONE", "z2"),
	}

	if s != nil && s.store != nil {
		if dbCfg, found, err := s.store.GetPlatformStorageConfig(); err == nil && found {
			obj = yuntuembed.ObjectStorageConfig{
				Enabled:         dbCfg.Enabled,
				PersistResults:  dbCfg.PersistResults || dbCfg.Enabled,
				Provider:        strings.TrimSpace(dbCfg.Provider),
				Endpoint:        strings.TrimSpace(dbCfg.Endpoint),
				AccessKeyID:     strings.TrimSpace(dbCfg.AccessKeyID),
				SecretAccessKey: strings.TrimSpace(dbCfg.SecretAccessKey),
				BucketName:      strings.TrimSpace(dbCfg.BucketName),
				PublicDomain:    strings.TrimSpace(dbCfg.PublicDomain),
				Region:          strings.TrimSpace(dbCfg.Region),
				ApiPrefix:       strings.TrimSpace(dbCfg.ApiPrefix),
				MaterialsPrefix: strings.TrimSpace(dbCfg.MaterialsPrefix),
				Zone:            strings.TrimSpace(dbCfg.Zone),
			}
			if obj.Provider == "" {
				obj.Provider = "tos"
			}
			if obj.Provider == "tos" && (obj.Endpoint != "" || (obj.Region != "" && !strings.EqualFold(obj.Region, "auto"))) {
				if s3Ep, _, normRegion, epErr := yuntuembed.ResolveTOSEndpoints(obj.Endpoint, obj.BucketName, obj.Region); epErr == nil {
					obj.Endpoint = s3Ep
					obj.Region = normRegion
				}
			}
			if strings.TrimSpace(dbCfg.JdPrefix) != "" {
				jdPrefix = strings.TrimSpace(dbCfg.JdPrefix)
			}
			configured = obj.BucketName != "" && obj.AccessKeyID != "" && obj.SecretAccessKey != ""
			return obj, jdPrefix, configured, "server_config"
		}
	}

	provider := strings.TrimSpace(os.Getenv("STORAGE_PROVIDER"))
	if provider == "" {
		if firstNonEmptyEnv("TOS_BUCKET_NAME", "TOS_BUCKET", "TOS_ENDPOINT") != "" {
			provider = "tos"
		} else {
			provider = "oss"
		}
	}
	obj.Provider = strings.ToLower(provider)
	obj.Endpoint = firstNonEmptyEnv("TOS_ENDPOINT", "S3_ENDPOINT")
	obj.AccessKeyID = firstNonEmptyEnv("TOS_ACCESS_KEY_ID", "TOS_ACCESS_KEY", "S3_ACCESS_KEY_ID", "R2_ACCESS_KEY_ID")
	obj.SecretAccessKey = firstNonEmptyEnv("TOS_SECRET_ACCESS_KEY", "TOS_SECRET_KEY", "S3_SECRET_ACCESS_KEY", "R2_SECRET_ACCESS_KEY")
	obj.BucketName = firstNonEmptyEnv("TOS_BUCKET_NAME", "TOS_BUCKET", "S3_BUCKET_NAME", "S3_BUCKET", "R2_BUCKET_NAME")
	obj.PublicDomain = firstNonEmptyEnv("TOS_PUBLIC_DOMAIN", "S3_PUBLIC_DOMAIN", "R2_PUBLIC_DOMAIN")
	obj.Region = firstNonEmptyEnv("TOS_REGION", "S3_REGION")
	if obj.Region == "" {
		obj.Region = "cn-beijing"
	}
	if obj.Provider == "tos" && (obj.Endpoint != "" || (obj.Region != "" && !strings.EqualFold(obj.Region, "auto"))) {
		if s3Ep, _, normRegion, epErr := yuntuembed.ResolveTOSEndpoints(obj.Endpoint, obj.BucketName, obj.Region); epErr == nil {
			obj.Endpoint = s3Ep
			obj.Region = normRegion
		}
	}

	configured = obj.BucketName != "" && obj.AccessKeyID != "" && obj.SecretAccessKey != ""
	if configured {
		obj.Enabled = envBoolOrFallback("STORAGE_ENABLED", true)
		obj.PersistResults = envBoolOrFallback("STORAGE_PERSIST_RESULTS", obj.Enabled)
		return obj, jdPrefix, true, "env"
	}
	return obj, jdPrefix, false, "none"
}

// ResolveEffectiveJdAssetsPrefix 解析京东视觉资产与商品底库目录前缀（默认「资产库/」）。
func (s *Server) ResolveEffectiveJdAssetsPrefix() string {
	if s != nil && s.store != nil {
		if dbCfg, found, err := s.store.GetPlatformStorageConfig(); err == nil && found {
			if p := strings.TrimSpace(dbCfg.JdAssetsPrefix); p != "" {
				return p
			}
		}
	}
	return envStringOrFallback("STORAGE_JD_ASSETS_PREFIX", "资产库/")
}

// ResolveEnterpriseObjectStorage 向嵌入式云图创作引擎提供管理台统一保存的对象存储配置。
func (b *YuntuBridge) ResolveEnterpriseObjectStorage(_ context.Context) map[string]any {
	if b == nil || b.server == nil {
		return nil
	}
	obj, _, configured, source := b.server.ResolveEffectiveStorageConfig()
	if source == "none" {
		return nil
	}
	if source == "env" && !configured {
		return nil
	}
	// 仅在管理员通过后台显式持久化配置，或环境变量已配置且未关闭持久化时桥接至创作引擎。
	if source == "env" && !obj.PersistResults {
		return nil
	}
	return map[string]any{
		"enabled":         obj.Enabled,
		"persistResults":  obj.PersistResults,
		"provider":        obj.Provider,
		"region":          obj.Region,
		"endpoint":        obj.Endpoint,
		"accessKeyId":     obj.AccessKeyID,
		"secretAccessKey": obj.SecretAccessKey,
		"bucketName":      obj.BucketName,
		"publicDomain":    obj.PublicDomain,
		"apiPrefix":       obj.ApiPrefix,
		"materialsPrefix": obj.MaterialsPrefix,
		"zone":            obj.Zone,
	}
}

type techStorageConfigPayload struct {
	Enabled         bool   `json:"enabled"`
	PersistResults  *bool  `json:"persistResults,omitempty"`
	Provider        string `json:"provider"`
	Region          string `json:"region"`
	Endpoint        string `json:"endpoint"`
	BucketName      string `json:"bucketName"`
	PublicDomain    string `json:"publicDomain"`
	AccessKeyID     string `json:"accessKeyId"`
	SecretAccessKey string `json:"secretAccessKey"`
	ApiPrefix       string `json:"apiPrefix"`
	MaterialsPrefix string `json:"materialsPrefix"`
	JdPrefix        string `json:"jdPrefix"`
	JdAssetsPrefix  string `json:"jdAssetsPrefix"`
	Zone            string `json:"zone"`
}

func (s *Server) buildTechStorageView() map[string]any {
	obj, jdPrefix, configured, source := s.ResolveEffectiveStorageConfig()
	jdAssetsPrefix := s.ResolveEffectiveJdAssetsPrefix()
	var updatedBy string
	var updatedAt int64
	if s != nil && s.store != nil {
		if dbCfg, found, err := s.store.GetPlatformStorageConfig(); err == nil && found {
			updatedBy = dbCfg.UpdatedBy
			updatedAt = dbCfg.UpdatedAt
		}
	}
	return map[string]any{
		"enabled":         obj.Enabled,
		"persistResults":  obj.PersistResults,
		"provider":        obj.Provider,
		"region":          obj.Region,
		"endpoint":        obj.Endpoint,
		"bucketName":      obj.BucketName,
		"publicDomain":    obj.PublicDomain,
		"accessKeyId":     obj.AccessKeyID,
		"hasSecret":       strings.TrimSpace(obj.SecretAccessKey) != "",
		"maskedSecret":    maskSecretPreview(obj.SecretAccessKey),
		"apiPrefix":       obj.ApiPrefix,
		"materialsPrefix": obj.MaterialsPrefix,
		"jdPrefix":        jdPrefix,
		"jdAssetsPrefix":  jdAssetsPrefix,
		"zone":            obj.Zone,
		"configured":      configured,
		"source":          source,
		"updatedBy":       updatedBy,
		"updatedAt":       updatedAt,
	}
}

func normalizeStoragePayload(req techStorageConfigPayload, existingSecret string) (store.PlatformStorageConfig, yuntuembed.ObjectStorageConfig, error) {
	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	switch provider {
	case "", "tos":
		provider = "tos"
	case "oss", "qiniu":
	default:
		return store.PlatformStorageConfig{}, yuntuembed.ObjectStorageConfig{}, fmt.Errorf("不支持的对象存储服务商: %s", provider)
	}

	region := strings.TrimSpace(req.Region)
	if region == "" {
		region = "cn-beijing"
	}
	endpoint := strings.TrimSpace(req.Endpoint)
	bucketName := strings.TrimSpace(req.BucketName)
	publicDomain := strings.TrimSpace(req.PublicDomain)
	accessKey := strings.TrimSpace(req.AccessKeyID)
	secretKey := strings.TrimSpace(req.SecretAccessKey)
	if secretKey == "" {
		secretKey = strings.TrimSpace(existingSecret)
	}
	apiPrefix := strings.TrimSpace(req.ApiPrefix)
	if apiPrefix == "" {
		apiPrefix = "seedance/"
	}
	materialsPrefix := strings.TrimSpace(req.MaterialsPrefix)
	if materialsPrefix == "" {
		materialsPrefix = "canvas-materials/"
	}
	jdPrefix := strings.TrimSpace(req.JdPrefix)
	if jdPrefix == "" {
		jdPrefix = "产出图文内容/"
	}
	jdAssetsPrefix := strings.TrimSpace(req.JdAssetsPrefix)
	if jdAssetsPrefix == "" {
		jdAssetsPrefix = "资产库/"
	}
	zone := strings.TrimSpace(req.Zone)
	if zone == "" {
		zone = "z2"
	}
	persistResults := req.Enabled
	if req.PersistResults != nil {
		persistResults = *req.PersistResults
	}

	if endpoint != "" {
		checkEp := endpoint
		if !strings.Contains(checkEp, "://") {
			checkEp = "https://" + checkEp
		}
		if !yuntuembed.CustomStorageEndpointAllowed(checkEp, isProductionRuntime()) {
			return store.PlatformStorageConfig{}, yuntuembed.ObjectStorageConfig{}, errors.New("对象存储 Endpoint 不符合安全规范")
		}
	}
	if publicDomain != "" {
		checkPub := publicDomain
		if !strings.Contains(checkPub, "://") {
			checkPub = "https://" + checkPub
		}
		if !yuntuembed.CustomStorageEndpointAllowed(checkPub, isProductionRuntime()) {
			return store.PlatformStorageConfig{}, yuntuembed.ObjectStorageConfig{}, errors.New("公开访问域名不符合安全规范")
		}
	}

	if provider == "tos" && (endpoint != "" || region != "") {
		s3Ep, _, normRegion, err := yuntuembed.ResolveTOSEndpoints(endpoint, bucketName, region)
		if err != nil && req.Enabled {
			return store.PlatformStorageConfig{}, yuntuembed.ObjectStorageConfig{}, err
		}
		if err == nil {
			endpoint = s3Ep
			region = normRegion
		}
	}

	if req.Enabled {
		if bucketName == "" || accessKey == "" || secretKey == "" {
			return store.PlatformStorageConfig{}, yuntuembed.ObjectStorageConfig{}, errors.New("启用对象存储时，存储桶名称（Bucket）、AccessKey ID 与 SecretAccessKey 不能为空")
		}
		if provider == "qiniu" && publicDomain == "" {
			return store.PlatformStorageConfig{}, yuntuembed.ObjectStorageConfig{}, errors.New("七牛云存储必须填写公开访问域名或 CDN 测试域名")
		}
		if (provider == "oss" || provider == "tos") && endpoint == "" {
			return store.PlatformStorageConfig{}, yuntuembed.ObjectStorageConfig{}, errors.New("请填写对象存储接入点（Endpoint）")
		}
	}

	dbCfg := store.PlatformStorageConfig{
		Enabled:         req.Enabled,
		PersistResults:  persistResults,
		Provider:        provider,
		Region:          region,
		Endpoint:        endpoint,
		BucketName:      bucketName,
		PublicDomain:    publicDomain,
		AccessKeyID:     accessKey,
		SecretAccessKey: secretKey,
		ApiPrefix:       apiPrefix,
		MaterialsPrefix: materialsPrefix,
		JdPrefix:        jdPrefix,
		JdAssetsPrefix:  jdAssetsPrefix,
		Zone:            zone,
	}
	objCfg := yuntuembed.ObjectStorageConfig{
		Enabled:         req.Enabled,
		PersistResults:  persistResults,
		Provider:        provider,
		Region:          region,
		Endpoint:        endpoint,
		BucketName:      bucketName,
		PublicDomain:    publicDomain,
		AccessKeyID:     accessKey,
		SecretAccessKey: secretKey,
		ApiPrefix:       apiPrefix,
		MaterialsPrefix: materialsPrefix,
		Zone:            zone,
	}
	return dbCfg, objCfg, nil
}

// GET /api/tech/storage/config 返回平台统一对象存储配置（密钥脱敏）。
func (s *Server) handleGetTechStorageConfig(w http.ResponseWriter, _ *http.Request) {
	writeOK(w, s.buildTechStorageView())
}

// PUT /api/tech/storage/config 保存平台统一对象存储配置至服务端。
func (s *Server) handleSaveTechStorageConfig(w http.ResponseWriter, r *http.Request) {
	var req techStorageConfigPayload
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "解析存储配置参数失败")
		return
	}
	curObj, _, _, _ := s.ResolveEffectiveStorageConfig()
	dbCfg, _, err := normalizeStoragePayload(req, curObj.SecretAccessKey)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	uid, _, _, actorName, _ := s.actorOrgScope(r)
	dbCfg.UpdatedBy = actorName
	if err := s.store.SavePlatformStorageConfig(dbCfg); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存对象存储配置失败")
		return
	}
	s.store.RecordBizLog(
		"tech", 0, "", uid, actorName,
		"更新对象存储配置",
		fmt.Sprintf("%s / %s", dbCfg.Provider, dbCfg.BucketName),
		fmt.Sprintf("enabled=%v, region=%s, jdPrefix=%s", dbCfg.Enabled, dbCfg.Region, dbCfg.JdPrefix),
	)
	writeOK(w, s.buildTechStorageView())
}

// POST /api/tech/storage/test 验证当前输入或已保存的对象存储连通性与公网读写权限。
func (s *Server) handleTestTechStorageConfig(w http.ResponseWriter, r *http.Request) {
	var req techStorageConfigPayload
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "解析探测配置参数失败")
		return
	}
	req.Enabled = true
	curObj, _, _, _ := s.ResolveEffectiveStorageConfig()
	dbCfg, objCfg, err := normalizeStoragePayload(req, curObj.SecretAccessKey)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	testURL, probeErr := yuntuembed.ProbeObjectStoreWithAccessCheck(r.Context(), objCfg, s.storageProbeHTTPClient())
	if probeErr != nil {
		writeErr(w, http.StatusBadGateway, probeErr.Error())
		return
	}
	writeOK(w, map[string]any{
		"ok":       true,
		"provider": dbCfg.Provider,
		"region":   dbCfg.Region,
		"endpoint": dbCfg.Endpoint,
		"testUrl":  testURL,
		"message":  "存储桶写入与公开外链访问验证通过",
	})
}

func (s *Server) uploadObjectWithPrefix(ctx context.Context, rootPrefix, subDir, filename, contentType string, raw []byte, fallbackURL string) (string, error) {
	if s == nil || len(raw) == 0 {
		return fallbackURL, nil
	}
	obj, jdPrefix, configured, _ := s.ResolveEffectiveStorageConfig()
	if !configured || !obj.Enabled {
		return fallbackURL, nil
	}
	prefix := strings.Trim(rootPrefix, "/")
	if prefix == "" {
		prefix = strings.Trim(jdPrefix, "/")
	}
	if prefix == "" {
		prefix = "jd-graphic"
	}
	sub := strings.Trim(subDir, "/")
	cleanName := filepath.Base(strings.TrimSpace(filename))
	if cleanName == "" || cleanName == "." || cleanName == ".." {
		cleanName = fmt.Sprintf("file_%d.bin", time.Now().UnixMilli())
	}
	yearMonth := time.Now().In(store.ShanghaiTZ).Format("200601")
	key := fmt.Sprintf("%s/%s/%s", prefix, yearMonth, cleanName)
	if sub != "" {
		key = fmt.Sprintf("%s/%s/%s/%s", prefix, sub, yearMonth, cleanName)
	}
	if strings.TrimSpace(contentType) == "" {
		contentType = http.DetectContentType(raw)
	}
	putCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err := yuntuembed.PutObjectBytes(putCtx, obj, key, contentType, raw); err != nil {
		if strings.TrimSpace(os.Getenv("STORAGE_FALLBACK_LOCAL")) == "1" {
			log.Printf("[object-storage] 上传 %s 至 %s 失败，按 STORAGE_FALLBACK_LOCAL=1 回退本地路径: %v", key, obj.Provider, err)
			return fallbackURL, nil
		}
		return "", fmt.Errorf("上传素材至对象存储(%s)失败: %w", obj.Provider, err)
	}
	return yuntuembed.PermanentObjectURL(obj, key), nil
}

func (s *Server) uploadJdAssetToObjectStore(ctx context.Context, subDir, filename, contentType string, raw []byte, localURL string) (string, error) {
	_, jdPrefix, _, _ := s.ResolveEffectiveStorageConfig()
	return s.uploadObjectWithPrefix(ctx, jdPrefix, subDir, filename, contentType, raw, localURL)
}

func resolveJdVisualAssetCloudFolder(assetKind string) string {
	switch strings.TrimSpace(assetKind) {
	case model.JdVisualAssetKindPoseSingle:
		return "动作线稿"
	case model.JdVisualAssetKindEnvSheet:
		return "实景空镜组"
	case model.JdVisualAssetKindColorHarmony:
		return "穿搭色卡"
	case model.JdVisualAssetKindPersonaCard:
		return "素人骨相卡"
	case model.JdVisualAssetKindCameraCard, model.JdVisualAssetKindLightingRule:
		return "机位与光影规则"
	case model.JdVisualAssetKindSceneRecipe:
		return "实拍空镜剧本"
	default:
		if k := strings.TrimSpace(assetKind); k != "" {
			return k
		}
		return "其他资产"
	}
}

func sanitizeJdAssetToken(raw, fallback string) string {
	cleaned := strings.TrimSpace(raw)
	if cleaned != "" {
		var sb strings.Builder
		for _, r := range cleaned {
			if r < 32 {
				continue
			}
			switch r {
			case '/', '\\', ':', '*', '?', '"', '<', '>', '|', '#', '%', ' ':
				sb.WriteByte('_')
			default:
				sb.WriteRune(r)
			}
		}
		cleaned = strings.Trim(sb.String(), ". _")
	}
	if cleaned == "" {
		return fallback
	}
	return cleaned
}

func resolveJdVisualAssetRuleFilename(item model.JdVisualAssetItem) string {
	uid := strings.TrimSpace(item.AssetUID)
	for _, prefix := range []string{"persona:", "camera:", "lighting:", "pose:", "env:", "color:"} {
		uid = strings.TrimPrefix(uid, prefix)
	}
	base := sanitizeJdAssetToken(uid, fmt.Sprintf("asset_%d", item.ID))
	if !strings.HasSuffix(strings.ToLower(base), ".json") {
		base += ".json"
	}
	return base
}

func buildJdVisualAssetRuleJSON(item model.JdVisualAssetItem) []byte {
	payload := map[string]any{
		"asset_uid":    item.AssetUID,
		"asset_kind":   item.AssetKind,
		"slot":         item.Slot,
		"cat_l3":       item.CatL3,
		"product_mode": item.ProductMode,
		"gender":       item.Gender,
		"prompt_text":  item.PromptText,
		"enabled":      item.Enabled,
	}
	if strings.TrimSpace(item.MetaJSON) != "" {
		var metaObj any
		if err := json.Unmarshal([]byte(item.MetaJSON), &metaObj); err == nil {
			payload["meta"] = metaObj
		}
	}
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return []byte("{}\n")
	}
	return append(b, '\n')
}

func (s *Server) resolveJdSkuMultiviewCloudLocation(skuPoolID int64, skuID, fileName string) (string, string) {
	resolvedSKU := strings.TrimSpace(skuID)
	if resolvedSKU == "" && s != nil && s.store != nil && skuPoolID > 0 {
		if item, err := s.store.GetJdSkuPoolItem(skuPoolID); err == nil && item != nil {
			resolvedSKU = strings.TrimSpace(item.SkuID)
		}
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(fileName)))
	if ext == "" {
		ext = ".jpg"
	}
	base := sanitizeJdAssetToken(resolvedSKU, fmt.Sprintf("pool_%d", skuPoolID))
	if resolvedSKU != "" && s != nil && s.store != nil && skuPoolID > 0 {
		if all, err := s.store.ListAllJdSkuMultiviews(); err == nil {
			for _, other := range all {
				if other.ID != skuPoolID && strings.EqualFold(strings.TrimSpace(other.SkuID), resolvedSKU) {
					base = fmt.Sprintf("%s_%d", base, skuPoolID)
					break
				}
			}
		}
	}
	return "商品多视图", base + ext
}

func (s *Server) uploadJdSkuRefToObjectStore(ctx context.Context, skuPoolID int64, filename, contentType string, raw []byte, fallbackURL string) (string, error) {
	jdAssetsPrefix := s.ResolveEffectiveJdAssetsPrefix()
	folder := fmt.Sprintf("商品参考图/%d", skuPoolID)
	if s != nil && s.store != nil && skuPoolID > 0 {
		if item, err := s.store.GetJdSkuPoolItem(skuPoolID); err == nil && item != nil {
			if skuTok := sanitizeJdAssetToken(item.SkuID, ""); skuTok != "" {
				folder = "商品参考图/" + skuTok
			}
		}
	}
	urlStr, _, _, err := s.uploadDeterministicJdObjectWithPrefix(ctx, jdAssetsPrefix, folder, filename, contentType, raw, fallbackURL)
	return urlStr, err
}

func resolveJdPostDateFolder(_ string, createdAtMs int64) string {
	if createdAtMs > 0 {
		return time.UnixMilli(createdAtMs).In(store.ShanghaiTZ).Format("2006-01-02")
	}
	return time.Now().In(store.ShanghaiTZ).Format("2006-01-02")
}

func sanitizeJdPostTitleFolder(title, skuID string, contentID int64) string {
	cleaned := strings.TrimSpace(title)
	if cleaned != "" {
		var sb strings.Builder
		lastUnderscore := false
		for _, r := range cleaned {
			if r < 32 {
				continue
			}
			switch r {
			case '/', '\\', ':', '*', '?', '"', '<', '>', '|', '#', '%':
				if !lastUnderscore {
					sb.WriteByte('_')
					lastUnderscore = true
				}
			default:
				sb.WriteRune(r)
				lastUnderscore = (r == '_')
			}
		}
		cleaned = strings.Trim(sb.String(), ". _")
		runes := []rune(cleaned)
		if len(runes) > 80 {
			cleaned = strings.Trim(string(runes[:80]), ". _")
		}
	}
	if cleaned != "" {
		return cleaned
	}
	if s := strings.TrimSpace(skuID); s != "" {
		return fmt.Sprintf("SKU_%s_%d", s, contentID)
	}
	return fmt.Sprintf("稿件_%d", contentID)
}

func (s *Server) resolveUniqueJdPostFolderName(bizType, dateFolder, title, skuID string, contentID int64) string {
	base := sanitizeJdPostTitleFolder(title, skuID, contentID)
	if s == nil || s.store == nil || contentID <= 0 {
		return base
	}
	if strings.TrimSpace(bizType) == "" {
		bizType = "graphic"
	}
	list, err := s.store.ListJdContentsScoped(bizType, "", "", "", "", 0, 0)
	if err != nil {
		return base
	}
	for _, other := range list {
		if other.ID == contentID {
			continue
		}
		if resolveJdPostDateFolder(other.AssignDate, other.CreatedAt) != dateFolder {
			continue
		}
		if sanitizeJdPostTitleFolder(other.Title, other.SkuID, other.ID) == base {
			return fmt.Sprintf("%s_%d", base, contentID)
		}
	}
	return base
}

func formatJdPostCopyTxt(title, bodyText string) []byte {
	t := strings.TrimSpace(title)
	b := strings.TrimSpace(bodyText)
	switch {
	case t != "" && b != "":
		return []byte(t + "\n\n" + b + "\n")
	case t != "":
		return []byte(t + "\n")
	case b != "":
		return []byte(b + "\n")
	default:
		return []byte("\n")
	}
}

func (s *Server) resolveJdPostFolderKeyPrefix(jdPrefix string, item model.JdContentItem) string {
	prefix := strings.Trim(jdPrefix, "/")
	if prefix == "" {
		prefix = "产出图文内容"
	}
	bizType := strings.TrimSpace(item.BizType)
	if bizType == "" {
		bizType = "graphic"
	}
	dateFolder := resolveJdPostDateFolder(item.AssignDate, item.CreatedAt)
	titleFolder := s.resolveUniqueJdPostFolderName(bizType, dateFolder, item.Title, item.SkuID, item.ID)
	if bizType == "video" {
		return path.Clean(fmt.Sprintf("%s/短视频/%s/%s", prefix, dateFolder, titleFolder))
	}
	return path.Clean(fmt.Sprintf("%s/%s/%s", prefix, dateFolder, titleFolder))
}

func (s *Server) buildJdPostObjectKey(jdPrefix string, item model.JdContentItem, filename string) string {
	cleanName := filepath.Base(strings.TrimSpace(filename))
	if cleanName == "" || cleanName == "." || cleanName == ".." {
		cleanName = fmt.Sprintf("file_%d.bin", time.Now().UnixMilli())
	}
	folderPrefix := s.resolveJdPostFolderKeyPrefix(jdPrefix, item)
	return path.Clean(folderPrefix + "/" + cleanName)
}

func (s *Server) uploadJdPostObjectWithFolderPrefix(
	ctx context.Context,
	obj yuntuembed.ObjectStorageConfig,
	configured bool,
	folderPrefix, filename, contentType string,
	raw []byte,
	fallbackURL string,
) (string, error) {
	if len(raw) == 0 || !configured || !obj.Enabled {
		return fallbackURL, nil
	}
	cleanName := filepath.Base(strings.TrimSpace(filename))
	if cleanName == "" || cleanName == "." || cleanName == ".." {
		cleanName = fmt.Sprintf("file_%d.bin", time.Now().UnixMilli())
	}
	key := path.Clean(strings.TrimRight(folderPrefix, "/") + "/" + cleanName)
	if strings.TrimSpace(contentType) == "" {
		contentType = http.DetectContentType(raw)
	}
	putCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err := yuntuembed.PutObjectBytes(putCtx, obj, key, contentType, raw); err != nil {
		if strings.TrimSpace(os.Getenv("STORAGE_FALLBACK_LOCAL")) == "1" {
			log.Printf("[object-storage] 上传产物 %s 至 %s 失败，按 STORAGE_FALLBACK_LOCAL=1 回退本地路径: %v", key, obj.Provider, err)
			return fallbackURL, nil
		}
		return "", fmt.Errorf("上传产物至对象存储(%s)失败: %w", obj.Provider, err)
	}
	return yuntuembed.PermanentObjectURL(obj, key), nil
}

func (s *Server) uploadJdPostObject(ctx context.Context, item model.JdContentItem, filename, contentType string, raw []byte, fallbackURL string) (string, error) {
	if s == nil || len(raw) == 0 {
		return fallbackURL, nil
	}
	obj, jdPrefix, configured, _ := s.ResolveEffectiveStorageConfig()
	if !configured || !obj.Enabled {
		return fallbackURL, nil
	}
	folderPrefix := s.resolveJdPostFolderKeyPrefix(jdPrefix, item)
	return s.uploadJdPostObjectWithFolderPrefix(ctx, obj, configured, folderPrefix, filename, contentType, raw, fallbackURL)
}

func (s *Server) syncJdPostCopyTxt(ctx context.Context, item model.JdContentItem, localItemDir string) error {
	bodyForTxt := item.BodyText
	if item.BizType != "video" {
		bodyForTxt = cleanJdGraphicExportBody(item.BodyText)
	}
	raw := formatJdPostCopyTxt(item.Title, bodyForTxt)
	if s != nil {
		obj, _, configured, _ := s.ResolveEffectiveStorageConfig()
		if configured && obj.Enabled {
			uploadedURL, err := s.uploadJdPostObject(ctx, item, "文案.txt", "text/plain; charset=utf-8", raw, "")
			if err != nil {
				return err
			}
			if isHTTPURL(uploadedURL) {
				if strings.TrimSpace(localItemDir) != "" {
					_ = os.Remove(filepath.Join(localItemDir, "文案.txt"))
				}
				return nil
			}
		}
	}
	if strings.TrimSpace(localItemDir) != "" {
		if err := os.MkdirAll(localItemDir, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(localItemDir, "文案.txt"), raw, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) uploadAiGatewayOutputToObjectStore(ctx context.Context, filename, contentType string, raw []byte) (string, error) {
	if s == nil {
		return "", nil
	}
	obj, _, configured, _ := s.ResolveEffectiveStorageConfig()
	if !configured || !obj.Enabled || !obj.PersistResults {
		return "", nil
	}
	apiPrefix := strings.Trim(obj.ApiPrefix, "/")
	if apiPrefix == "" {
		apiPrefix = "seedance"
	}
	return s.uploadObjectWithPrefix(ctx, apiPrefix, "ai-outputs", filename, contentType, raw, "")
}

// buildDeterministicJdObjectKey 生成不带时间分片的确定性对象存储 Key，保证同一资产重复导入幂等覆盖。
func buildDeterministicJdObjectKey(rootPrefix, subCategory, relKey string) string {
	prefix := strings.Trim(rootPrefix, "/")
	if prefix == "" {
		prefix = "资产库"
	}
	sub := strings.Trim(filepath.ToSlash(subCategory), "/")
	cleanRel := strings.Trim(filepath.ToSlash(relKey), "/")
	parts := make([]string, 0, 3)
	parts = append(parts, prefix)
	if sub != "" {
		parts = append(parts, sub)
	}
	if cleanRel != "" {
		parts = append(parts, cleanRel)
	}
	return path.Clean(strings.Join(parts, "/"))
}

func (s *Server) uploadDeterministicJdObjectWithPrefix(ctx context.Context, rootPrefix, subCategory, relKey, contentType string, raw []byte, fallbackURL string) (finalURL string, objectKey string, uploaded bool, err error) {
	if s == nil || len(raw) == 0 {
		return fallbackURL, "", false, nil
	}
	obj, _, configured, _ := s.ResolveEffectiveStorageConfig()
	if !configured || !obj.Enabled {
		return fallbackURL, "", false, nil
	}
	key := buildDeterministicJdObjectKey(rootPrefix, subCategory, relKey)
	if strings.TrimSpace(contentType) == "" {
		contentType = http.DetectContentType(raw)
	}
	putCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if pErr := yuntuembed.PutObjectBytes(putCtx, obj, key, contentType, raw); pErr != nil {
		if strings.TrimSpace(os.Getenv("STORAGE_FALLBACK_LOCAL")) == "1" {
			log.Printf("[object-storage] 确定性上传 %s 至 %s 失败，按 STORAGE_FALLBACK_LOCAL=1 回退本地路径: %v", key, obj.Provider, pErr)
			return fallbackURL, "", false, nil
		}
		return "", "", false, fmt.Errorf("上传资产至对象存储(%s)失败: %w", obj.Provider, pErr)
	}
	return yuntuembed.PermanentObjectURL(obj, key), key, true, nil
}

// uploadDeterministicJdObject 使用「资产库」前缀确定性路径上传京东视觉资产/多视图；未开启对象存储时返回本地 fallbackURL。
func (s *Server) uploadDeterministicJdObject(ctx context.Context, subCategory, relKey, contentType string, raw []byte, fallbackURL string) (finalURL string, objectKey string, uploaded bool, err error) {
	return s.uploadDeterministicJdObjectWithPrefix(ctx, s.ResolveEffectiveJdAssetsPrefix(), subCategory, relKey, contentType, raw, fallbackURL)
}

// fetchJdReferenceImageBytes 在服务端回源生图参考图（多视图 / 视觉资产）时：
// 对火山 TOS 栅格图优先按 1920px JPG 拉取以减少 90% 公网流出流量与跨境等待；失败自动无缝回退原图。
func (s *Server) fetchJdReferenceImageBytes(ctx context.Context, objectKey, remoteURL string) ([]byte, error) {
	u := strings.TrimSpace(remoteURL)
	if isHTTPURL(u) {
		if parsed, pErr := url.Parse(u); pErr == nil && isVolcTosHost(parsed.Hostname()) && isProcessableRasterImagePath(parsed.Path) && !parsed.Query().Has("x-tos-process") {
			proc := *parsed
			q := proc.Query()
			q.Del("v")
			q.Set("x-tos-process", "image/resize,w_1920/quality,q_88/format,jpg")
			proc.RawQuery = q.Encode()
			procURL := proc.String()
			if ValidateSafeExternalEndpoint(procURL, false) == nil {
				client := sharedSafeExternalClient15s
				if s != nil && s.storageProbeClient != nil {
					client = s.storageProbeClient
				}
				reqCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
				req, rErr := http.NewRequestWithContext(reqCtx, http.MethodGet, procURL, nil)
				if rErr == nil {
					resp, doErr := client.Do(req)
					if doErr == nil && resp != nil {
						ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
						const maxRefBytes = 32 << 20
						data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxRefBytes+1))
						_ = resp.Body.Close()
						if resp.StatusCode == http.StatusOK && readErr == nil && len(data) > 0 && len(data) <= maxRefBytes && strings.HasPrefix(ct, "image/") {
							cancel()
							return data, nil
						}
					}
				}
				cancel()
			}
		}
	}
	return s.fetchJdObjectBytes(ctx, objectKey, remoteURL)
}

// fetchJdObjectBytes 优先通过已配置的云端对象存储 SDK 读取资产字节，无 objectKey 时校验 SSRF 后从远端 URL 拉取（严格仅允许安全图片或视频）。
func (s *Server) fetchJdObjectBytes(ctx context.Context, objectKey, remoteURL string) ([]byte, error) {
	return s.fetchJdObjectBytesWithOptions(ctx, objectKey, remoteURL, false)
}

// fetchJdExportObjectBytes 专用于 ZIP 导出拉取媒体或字幕文件：仅当导出文件名以 .vtt 结尾时额外放行合法 WEBVTT 字幕响应，其余严格按安全图片/视频校验。
func (s *Server) fetchJdExportObjectBytes(ctx context.Context, objectKey, remoteURL, entryName string) ([]byte, error) {
	allowVTT := strings.HasSuffix(strings.ToLower(strings.TrimSpace(entryName)), ".vtt")
	return s.fetchJdObjectBytesWithOptions(ctx, objectKey, remoteURL, allowVTT)
}

func (s *Server) fetchJdObjectBytesWithOptions(ctx context.Context, objectKey, remoteURL string, allowVTT bool) ([]byte, error) {
	u := strings.TrimSpace(remoteURL)
	cleanKey := strings.TrimPrefix(strings.TrimSpace(objectKey), "/")
	if s != nil {
		obj, _, configured, _ := s.ResolveEffectiveStorageConfig()
		if configured && obj.Enabled {
			var tryKeys []string
			if cleanKey != "" {
				tryKeys = append(tryKeys, cleanKey)
			}
			if isHTTPURL(u) {
				if parsed, pErr := url.Parse(u); pErr == nil {
					if urlPath := strings.TrimPrefix(strings.TrimSpace(parsed.Path), "/"); urlPath != "" && urlPath != cleanKey {
						tryKeys = append(tryKeys, urlPath)
					}
				}
			}
			for _, tk := range tryKeys {
				getCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
				data, err := yuntuembed.GetObjectBytes(getCtx, obj, tk)
				cancel()
				if err == nil && len(data) > 0 {
					return data, nil
				}
			}
		}
	}
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return nil, fmt.Errorf("缺少可用的云端回源地址: key=%q url=%q", cleanKey, u)
	}
	if sErr := ValidateSafeExternalEndpoint(u, false); sErr != nil {
		return nil, fmt.Errorf("云端回源地址未通过安全校验: %w", sErr)
	}
	client := sharedSafeExternalClient30s
	if s != nil && s.storageProbeClient != nil {
		client = s.storageProbeClient
	}
	reqCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("云端回源 HTTP 拉取失败: status=%d", resp.StatusCode)
	}
	headerCT := resp.Header.Get("Content-Type")
	if allowVTT {
		if err := validateSafeJdVTTHeaderContentType(headerCT); err != nil {
			return nil, fmt.Errorf("云端回源字幕类型被拒绝: %w", err)
		}
	} else {
		if err := validateSafeJdMediaHeaderContentType(headerCT); err != nil {
			return nil, fmt.Errorf("云端回源媒体类型被拒绝: %w", err)
		}
	}
	const maxFetchBytes = 64 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxFetchBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("云端回源返回空文件")
	}
	if len(data) > maxFetchBytes {
		return nil, fmt.Errorf("云端回源对象超过 64MB 限制")
	}
	if allowVTT {
		if err := validateJdVTTPayload(data); err != nil {
			return nil, fmt.Errorf("云端回源内容非有效字幕文件: %w", err)
		}
		return data, nil
	}
	if err := validateSafeJdMediaResponse(headerCT, data); err != nil {
		return nil, fmt.Errorf("云端回源内容非安全媒体文件: %w", err)
	}
	return data, nil
}

// validateSafeJdVTTHeaderContentType 校验远程 .vtt 字幕响应头 Content-Type：仅允许空、text/vtt、text/plain 或 application/octet-stream。
func validateSafeJdVTTHeaderContentType(headerCT string) error {
	raw := strings.TrimSpace(headerCT)
	if raw == "" {
		return nil
	}
	mt, _, err := mime.ParseMediaType(raw)
	if err != nil {
		mt = strings.TrimSpace(strings.SplitN(raw, ";", 2)[0])
	}
	mt = strings.ToLower(strings.TrimSpace(mt))
	switch mt {
	case "", "text/vtt", "text/plain", "application/octet-stream", "binary/octet-stream":
		return nil
	default:
		return fmt.Errorf("拒绝非字幕响应头 Content-Type=%s", mt)
	}
}

// validateJdVTTPayload 严格校验 WebVTT 字幕内容：必须以 WEBVTT 头部开头且不含脚本或 HTML/SVG 标签。
func validateJdVTTPayload(payload []byte) error {
	if len(payload) == 0 {
		return errors.New("空文件内容")
	}
	trimmed := strings.TrimSpace(strings.TrimPrefix(string(payload), "\xef\xbb\xbf"))
	if !strings.HasPrefix(trimmed, "WEBVTT") {
		return errors.New("字幕文件内容非有效 WEBVTT 格式")
	}
	if len(trimmed) > len("WEBVTT") {
		next := trimmed[len("WEBVTT")]
		if next != '\r' && next != '\n' && next != ' ' && next != '\t' {
			return errors.New("字幕文件内容非有效 WEBVTT 格式")
		}
	}
	lower := strings.ToLower(trimmed)
	if strings.Contains(lower, "<script") || strings.Contains(lower, "<html") || strings.Contains(lower, "<svg") {
		return errors.New("字幕文件包含不安全标签")
	}
	return nil
}

// validateSafeJdMediaHeaderContentType 校验远程媒体 HTTP 响应头 Content-Type：
// 若提供且非 application/octet-stream，则必须是安全的 image/*（排除 SVG）或 video/*。
func validateSafeJdMediaHeaderContentType(headerCT string) error {
	raw := strings.TrimSpace(headerCT)
	if raw == "" {
		return nil
	}
	mt, _, err := mime.ParseMediaType(raw)
	if err != nil {
		mt = strings.TrimSpace(strings.SplitN(raw, ";", 2)[0])
	}
	mt = strings.ToLower(strings.TrimSpace(mt))
	if mt == "" || mt == "application/octet-stream" || mt == "binary/octet-stream" {
		return nil
	}
	if mt == "image/svg+xml" || (!strings.HasPrefix(mt, "image/") && !strings.HasPrefix(mt, "video/")) {
		return fmt.Errorf("拒绝非安全媒体响应头 Content-Type=%s", mt)
	}
	return nil
}

// isSafeJdMediaMagicBytes 基于 http.DetectContentType 及 JPEG/PNG/GIF/WebP/MP4/MOV/WebM 二进制魔数校验，
// 防止将 text/html、application/json、text/plain、image/svg+xml、application/xml 等非媒体载荷伪装入库或导出。
func isSafeJdMediaMagicBytes(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	head := data
	if len(head) > 512 {
		head = head[:512]
	}
	detected := strings.ToLower(strings.TrimSpace(strings.SplitN(http.DetectContentType(head), ";", 2)[0]))
	switch detected {
	case "image/jpeg", "image/png", "image/gif", "image/webp", "image/bmp", "video/mp4", "video/webm":
		return true
	case "text/html", "text/plain", "text/xml", "application/xml", "application/json", "image/svg+xml":
		return false
	}
	// 常见图片魔数兜底
	if len(head) >= 3 && head[0] == 0xFF && head[1] == 0xD8 && head[2] == 0xFF {
		return true // JPEG
	}
	if len(head) >= 8 && bytes.Equal(head[:8], []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}) {
		return true // PNG
	}
	if len(head) >= 6 && (bytes.Equal(head[:6], []byte("GIF87a")) || bytes.Equal(head[:6], []byte("GIF89a"))) {
		return true // GIF
	}
	if len(head) >= 12 && bytes.Equal(head[:4], []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WEBP")) {
		return true // WebP
	}
	// WebM / Matroska EBML header
	if len(head) >= 4 && head[0] == 0x1A && head[1] == 0x45 && head[2] == 0xDF && head[3] == 0xA3 {
		return true
	}
	// MP4 / MOV / M4V / AVIF / HEIC（ISO BMFF ftyp box）
	if len(head) >= 12 && bytes.Equal(head[4:8], []byte("ftyp")) {
		boxSize := binary.BigEndian.Uint32(head[0:4])
		if boxSize == 0 || boxSize == 1 || (boxSize >= 12 && boxSize <= 4096) {
			brandOK := true
			for _, b := range head[8:12] {
				if b < 0x20 || b > 0x7E {
					brandOK = false
					break
				}
			}
			if brandOK {
				return true
			}
		}
	}
	// 少量 QuickTime MOV 直接以 wide/moov/mdat/free 原子头开始（前 4 字节为大端长度且首位为 0，避免文本误判）
	if len(head) >= 8 && head[0] == 0x00 &&
		(bytes.Equal(head[4:8], []byte("wide")) || bytes.Equal(head[4:8], []byte("moov")) || bytes.Equal(head[4:8], []byte("mdat")) || bytes.Equal(head[4:8], []byte("free"))) {
		boxSize := binary.BigEndian.Uint32(head[0:4])
		if boxSize >= 8 {
			return true
		}
	}
	return false
}

// validateSafeJdMediaResponse 联合校验 HTTP 响应头 Content-Type 与响应字节魔数，拦截非媒体内容。
func validateSafeJdMediaResponse(headerCT string, data []byte) error {
	if err := validateSafeJdMediaHeaderContentType(headerCT); err != nil {
		return err
	}
	if !isSafeJdMediaMagicBytes(data) {
		head := data
		if len(head) > 512 {
			head = head[:512]
		}
		detected := strings.ToLower(strings.TrimSpace(strings.SplitN(http.DetectContentType(head), ";", 2)[0]))
		return fmt.Errorf("字节魔数校验未通过（检测类型=%s），仅允许安全图片或视频文件", detected)
	}
	return nil
}

// resolveManagedObjectKeyFromURL 若 rawURL 指向当前平台对象存储桶内的已托管对象，则反解出规范化 objectKey；外部 URL 一律返回空串。
func (s *Server) resolveManagedObjectKeyFromURL(rawURL string) string {
	u := strings.TrimSpace(rawURL)
	if u == "" || s == nil {
		return ""
	}
	lower := strings.ToLower(u)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return ""
	}
	obj, _, configured, _ := s.ResolveEffectiveStorageConfig()
	if !configured || strings.TrimSpace(obj.BucketName) == "" {
		return ""
	}

	parsed, err := url.Parse(u)
	if err != nil || parsed.Host == "" {
		return ""
	}
	normalizedTarget := strings.ToLower(parsed.Scheme) + "://" + strings.ToLower(parsed.Host) + parsed.EscapedPath()

	var prefixes []string
	if probe := yuntuembed.PermanentObjectURL(obj, "__PROBE_OBJECT_KEY__"); probe != "" {
		if pp, pErr := url.Parse(probe); pErr == nil && pp.Host != "" {
			base := strings.TrimSuffix(pp.EscapedPath(), "/__PROBE_OBJECT_KEY__")
			prefixes = append(prefixes,
				"https://"+strings.ToLower(pp.Host)+base+"/",
				"http://"+strings.ToLower(pp.Host)+base+"/",
			)
		}
	}
	bucket := strings.TrimSpace(obj.BucketName)
	if strings.EqualFold(obj.Provider, "tos") && bucket != "" {
		if s3Ep, pubHost, _, epErr := yuntuembed.ResolveTOSEndpoints(obj.Endpoint, bucket, obj.Region); epErr == nil {
			for _, hostCand := range []string{pubHost, strings.TrimPrefix(strings.TrimPrefix(s3Ep, "https://"), "http://")} {
				h := strings.ToLower(strings.TrimRight(strings.TrimSpace(hostCand), "/"))
				if h == "" {
					continue
				}
				if strings.HasPrefix(h, strings.ToLower(bucket)+".") {
					prefixes = append(prefixes, "https://"+h+"/", "http://"+h+"/")
				} else {
					prefixes = append(prefixes,
						"https://"+strings.ToLower(bucket)+"."+h+"/",
						"http://"+strings.ToLower(bucket)+"."+h+"/",
						"https://"+h+"/"+bucket+"/",
						"http://"+h+"/"+bucket+"/",
					)
				}
			}
		}
	}

	rawRel := ""
	for _, pref := range prefixes {
		if strings.HasPrefix(normalizedTarget, pref) {
			rawRel = normalizedTarget[len(pref):]
			break
		}
	}
	if rawRel == "" {
		return ""
	}
	parts := strings.Split(strings.TrimPrefix(rawRel, "/"), "/")
	unescaped := make([]string, 0, len(parts))
	for _, seg := range parts {
		if seg == "" {
			continue
		}
		dec, uErr := url.PathUnescape(seg)
		if uErr != nil {
			dec = seg
		}
		if dec == "." || dec == ".." || strings.ContainsRune(dec, '\\') {
			return ""
		}
		unescaped = append(unescaped, dec)
	}
	if len(unescaped) == 0 {
		return ""
	}
	cleanKey := path.Clean(strings.Join(unescaped, "/"))
	if cleanKey == "" || cleanKey == "." || cleanKey == ".." || strings.HasPrefix(cleanKey, "../") {
		return ""
	}
	return strings.TrimPrefix(cleanKey, "/")
}

// deleteJdObjectTracked 在开启对象存储时同步删除云端对应对象，返回是否尝试云端删除及是否删除成功。
func (s *Server) deleteJdObjectTracked(ctx context.Context, objectKey string) (cloudAttempted bool, cloudDeleted bool) {
	cleanKey := strings.TrimPrefix(strings.TrimSpace(objectKey), "/")
	if s == nil || cleanKey == "" {
		return false, false
	}
	obj, _, configured, _ := s.ResolveEffectiveStorageConfig()
	if !configured || !obj.Enabled {
		return false, false
	}
	baseCtx := context.Background()
	if ctx != nil {
		baseCtx = context.WithoutCancel(ctx)
	}
	delCtx, cancel := context.WithTimeout(baseCtx, 8*time.Second)
	defer cancel()
	if err := yuntuembed.DeleteObject(delCtx, obj, cleanKey); err != nil {
		log.Printf("[object-storage] 清理云端对象 %s 失败（已忽略）: %v", cleanKey, err)
		return true, false
	}
	return true, true
}

// deleteJdObjectBestEffort 在开启对象存储时尽力清理云端对应对象，失败仅记日志。
func (s *Server) deleteJdObjectBestEffort(ctx context.Context, objectKey string) {
	_, _ = s.deleteJdObjectTracked(ctx, objectKey)
}

// POST /api/tech/storage/slim-and-sync 执行存量视觉资产与多视图瘦身并同步上云。
func (s *Server) handleSlimAndSyncJdStorage(w http.ResponseWriter, r *http.Request) {
	var req SlimAndSyncJdStorageOptions
	if r.ContentLength > 0 {
		if err := decodeJSON(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, "解析瘦身同步参数失败")
			return
		}
	} else {
		req = SlimAndSyncJdStorageOptions{
			SyncCloud:    true,
			EnforceQuota: true,
		}
	}
	result, err := s.SlimAndSyncJdStorage(r.Context(), req)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "执行资产瘦身与上云同步失败: "+err.Error())
		return
	}
	if !req.DryRun {
		uid, _, _, actorName, _ := s.actorOrgScope(r)
		s.store.RecordBizLog(
			"tech", 0, "", uid, actorName,
			"资产库瘦身与云端同步",
			result.CloudProvider,
			fmt.Sprintf("multiview=%d, assets=%d, synced=%d+%d, posts=%d, freed=%.2fMB",
				result.MultiviewConverted, result.VisualAssetsConverted,
				result.CloudSyncedAssets, result.CloudSyncedMultiviews, result.CloudSyncedPosts, result.FreedMB),
		)
	}
	writeOK(w, result)
}
