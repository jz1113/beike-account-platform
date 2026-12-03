package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	yuntuembed "beike.local/cloud/src/backend/embed"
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
	jdPrefix = envStringOrFallback("STORAGE_JD_PREFIX", "jd-graphic/")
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
	Zone            string `json:"zone"`
}

func (s *Server) buildTechStorageView() map[string]any {
	obj, jdPrefix, configured, source := s.ResolveEffectiveStorageConfig()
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
		jdPrefix = "jd-graphic/"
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
	yearMonth := time.Now().Format("200601")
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
