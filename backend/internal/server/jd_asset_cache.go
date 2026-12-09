package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

const (
	defaultJdLocalCacheMaxMB          = 3072
	defaultJdLocalCacheLowWatermark   = 0.85
	defaultJdComposedPreviewTTLHours  = 48
	defaultJdStagingTTLHours          = 24
	jdCacheTouchThrottleInterval      = 5 * time.Minute
	jdCacheQuotaCheckThrottleInterval = 2 * time.Minute
)

type jdCacheInflightCall struct {
	done chan struct{}
	path string
	err  error
}

type jdLocalAssetCacheManager struct {
	mu           sync.Mutex
	inflight     map[string]*jdCacheInflightCall
	lastTouchAt  map[string]time.Time
	lastQuotaRun atomic.Int64
	quotaRunning atomic.Bool
}

func (s *Server) assetCacheManager() *jdLocalAssetCacheManager {
	if s == nil {
		return nil
	}
	s.jdCacheOnce.Do(func() {
		s.jdCache = &jdLocalAssetCacheManager{
			inflight:    make(map[string]*jdCacheInflightCall),
			lastTouchAt: make(map[string]time.Time),
		}
	})
	return s.jdCache
}

func parseEnvPositiveInt(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		return fallback
	}
	return v
}

func jdLocalAssetCacheMaxBytes() int64 {
	mb := parseEnvPositiveInt("JD_LOCAL_ASSET_CACHE_MAX_MB", defaultJdLocalCacheMaxMB)
	return int64(mb) << 20
}

func jdComposedPreviewTTL() time.Duration {
	hrs := parseEnvPositiveInt("JD_COMPOSED_PREVIEW_TTL_HOURS", defaultJdComposedPreviewTTLHours)
	return time.Duration(hrs) * time.Hour
}

func jdStagingTTL() time.Duration {
	hrs := parseEnvPositiveInt("JD_STAGING_TTL_HOURS", defaultJdStagingTTLHours)
	return time.Duration(hrs) * time.Hour
}

// touchJdLocalAssetCache 节流刷新热缓存文件的 mtime（每 5 分钟最多刷新一次），供 LRU 淘汰排序使用。
func (s *Server) touchJdLocalAssetCache(filePath string) {
	mgr := s.assetCacheManager()
	clean := filepath.Clean(strings.TrimSpace(filePath))
	if mgr == nil || clean == "" || clean == "." {
		return
	}
	now := time.Now()
	mgr.mu.Lock()
	last, ok := mgr.lastTouchAt[clean]
	if ok && now.Sub(last) < jdCacheTouchThrottleInterval {
		mgr.mu.Unlock()
		return
	}
	if len(mgr.lastTouchAt) > 4096 {
		mgr.lastTouchAt = make(map[string]time.Time, 256)
	}
	mgr.lastTouchAt[clean] = now
	mgr.mu.Unlock()

	_ = os.Chtimes(clean, now, now)
}

func extractObjectKeyFromMetaJSON(metaJSON string) string {
	var m map[string]any
	if strings.TrimSpace(metaJSON) == "" || json.Unmarshal([]byte(metaJSON), &m) != nil {
		return ""
	}
	if k, ok := m["object_key"].(string); ok {
		return strings.TrimSpace(k)
	}
	return ""
}

func remoteBaseNameFromURL(rawURL, fallback string) string {
	u := strings.TrimSpace(rawURL)
	if u != "" {
		if parsed, err := url.Parse(u); err == nil {
			base := filepath.Base(parsed.Path)
			if base != "" && base != "." && base != "/" && base != ".." {
				return base
			}
		}
	}
	return fallback
}

func isHTTPURL(raw string) bool {
	u := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")
}

// resolveVisualAssetCachePath 解析视觉资产对应的本地热缓存文件路径。
func (s *Server) resolveVisualAssetCachePath(asset model.JdVisualAssetItem) string {
	if s == nil || s.store == nil {
		return ""
	}
	baseRoot := filepath.Clean(s.store.JdVisualAssetsDir())
	fp := strings.TrimSpace(asset.FilePath)
	if fp != "" {
		cleanFP := filepath.Clean(fp)
		if strings.HasPrefix(cleanFP, baseRoot+string(filepath.Separator)) {
			return cleanFP
		}
	}
	kind := strings.TrimSpace(asset.AssetKind)
	if kind == "" {
		return ""
	}
	fallbackName := sanitizeVisualAssetFileName(asset.AssetUID, "asset.jpg")
	fileName := remoteBaseNameFromURL(asset.FileURL, fallbackName)
	if kind == model.JdVisualAssetKindEnvSheet {
		gid := sanitizeVisualGroupDirName(asset.SceneGroupID)
		if gid != "" {
			return filepath.Join(baseRoot, kind, gid, fileName)
		}
	}
	if kind == model.JdVisualAssetKindColorHarmony {
		catDir := sanitizeVisualGroupDirName(asset.CatL3)
		if catDir != "" {
			return filepath.Join(baseRoot, kind, catDir, fileName)
		}
	}
	return filepath.Join(baseRoot, kind, fileName)
}

// runAssetCacheSingleflight 合并同一 localPath 的并发回源下载，并在独立超时上下文执行以防首个请求断开牵连其他等待方。
func (s *Server) runAssetCacheSingleflight(
	ctx context.Context,
	localPath string,
	fetchFn func(dlCtx context.Context) ([]byte, error),
) (string, error) {
	mgr := s.assetCacheManager()
	mgr.mu.Lock()
	call, ok := mgr.inflight[localPath]
	if !ok {
		call = &jdCacheInflightCall{done: make(chan struct{})}
		mgr.inflight[localPath] = call
		mgr.mu.Unlock()

		go func() {
			defer func() {
				mgr.mu.Lock()
				delete(mgr.inflight, localPath)
				mgr.mu.Unlock()
				close(call.done)
			}()
			dlCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
			defer cancel()

			data, fErr := fetchFn(dlCtx)
			if fErr != nil {
				call.err = fErr
				return
			}
			if wErr := writeFileAtomicBytes(localPath, data); wErr != nil {
				call.err = wErr
				return
			}
			s.touchJdLocalAssetCache(localPath)
			s.maybeEnforceJdLocalAssetCacheQuotaAsync()
			call.path = localPath
		}()
	} else {
		mgr.mu.Unlock()
	}

	select {
	case <-call.done:
		return call.path, call.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// EnsureVisualAssetLocal 确保视觉资产图片在本地缓存盘可用；若已被 LRU 淘汰且存在云端地址则自动 Singleflight 回源。
func (s *Server) EnsureVisualAssetLocal(ctx context.Context, asset model.JdVisualAssetItem) (string, error) {
	if s == nil || s.store == nil {
		return "", fmt.Errorf("server 未初始化")
	}
	localPath := s.resolveVisualAssetCachePath(asset)
	if localPath == "" {
		return "", fmt.Errorf("无法解析视觉资产本地缓存路径: uid=%s", asset.AssetUID)
	}
	if st, err := os.Stat(localPath); err == nil && !st.IsDir() && st.Size() > 0 {
		s.touchJdLocalAssetCache(localPath)
		return localPath, nil
	}
	objKey := extractObjectKeyFromMetaJSON(asset.MetaJSON)
	if objKey == "" && !isHTTPURL(asset.FileURL) {
		return "", fmt.Errorf("视觉资产本地文件缺失且无云端回源地址: uid=%s path=%s", asset.AssetUID, localPath)
	}

	return s.runAssetCacheSingleflight(ctx, localPath, func(dlCtx context.Context) ([]byte, error) {
		return s.fetchJdReferenceImageBytes(dlCtx, objKey, asset.FileURL)
	})
}

// EnsureJdSkuMultiviewLocal 确保 SKU 16:9 多视图在本地热缓存可用（支持本地路径、.png->.jpg 兼容及云端回源）。
func (s *Server) EnsureJdSkuMultiviewLocal(ctx context.Context, skuID int64, mvURL string) string {
	if s == nil || s.store == nil {
		return ""
	}
	u := strings.TrimSpace(mvURL)
	if u == "" {
		return ""
	}
	if strings.HasPrefix(u, "/api/jd/graphic/sku-files/") {
		if local := s.resolveJdSkuMultiviewLocalPath(skuID, u); local != "" {
			s.touchJdLocalAssetCache(local)
			return local
		}
		// 兼容旧链接 .png -> 已瘦身 .jpg
		if strings.HasSuffix(strings.ToLower(u), ".png") {
			jpgURL := u[:len(u)-4] + ".jpg"
			if local := s.resolveJdSkuMultiviewLocalPath(skuID, jpgURL); local != "" {
				s.touchJdLocalAssetCache(local)
				return local
			}
		}
		// 若本地已被淘汰，尝试从数据库最新记录的云端 URL 回源
		if skuID > 0 {
			if item, err := s.store.GetJdSkuPoolItem(skuID); err == nil && item != nil && item.Multiview != nil && isHTTPURL(item.Multiview.URL) {
				u = strings.TrimSpace(item.Multiview.URL)
			} else {
				return ""
			}
		} else {
			return ""
		}
	}
	if !isHTTPURL(u) || skuID <= 0 {
		return ""
	}
	baseName := filepath.Base(remoteBaseNameFromURL(u, "multiview_cached.jpg"))
	if baseName == "" || baseName == "." || baseName == ".." {
		sum := sha256.Sum256([]byte(u))
		baseName = "multiview_" + hex.EncodeToString(sum[:])[:8] + ".jpg"
	}
	skuRoot := filepath.Clean(filepath.Join(s.store.DataDir(), "jd_sku_pool", strconv.FormatInt(skuID, 10)))
	localPath := filepath.Join(skuRoot, baseName)
	if st, err := os.Stat(localPath); err == nil && !st.IsDir() && st.Size() > 0 {
		s.touchJdLocalAssetCache(localPath)
		return localPath
	}

	gotPath, err := s.runAssetCacheSingleflight(ctx, localPath, func(dlCtx context.Context) ([]byte, error) {
		jdAssetsPrefix := s.ResolveEffectiveJdAssetsPrefix()
		mvFolder, mvRelKey := s.resolveJdSkuMultiviewCloudLocation(skuID, "", baseName)
		mvObjKey := buildDeterministicJdObjectKey(jdAssetsPrefix, mvFolder, mvRelKey)
		data, fErr := s.fetchJdReferenceImageBytes(dlCtx, mvObjKey, u)
		if fErr != nil {
			return nil, fErr
		}
		if len(data) == 0 {
			return nil, fmt.Errorf("回源下载多视图为空: %s", u)
		}
		return data, nil
	})
	if err != nil {
		return ""
	}
	return gotPath
}

func (s *Server) maybeEnforceJdLocalAssetCacheQuotaAsync() {
	mgr := s.assetCacheManager()
	if mgr == nil {
		return
	}
	nowUnix := time.Now().Unix()
	last := mgr.lastQuotaRun.Load()
	if nowUnix-last < int64(jdCacheQuotaCheckThrottleInterval.Seconds()) {
		return
	}
	if !mgr.quotaRunning.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer mgr.quotaRunning.Store(false)
		mgr.lastQuotaRun.Store(time.Now().Unix())
		evicted, freed := s.EnforceJdLocalAssetCacheQuota()
		if evicted > 0 {
			log.Printf("[jd-asset-cache] 本地热缓存超限触发 LRU 淘汰: evicted=%d freed=%.2f MB", evicted, float64(freed)/(1024*1024))
		}
	}()
}

// EnforceJdLocalAssetCacheQuota 检查视觉资产与多视图本地磁盘占用；超出配额时仅按 LRU 淘汰「已确认拥有云端 URL」的本地副本，永不删除纯本地资产。
func (s *Server) EnforceJdLocalAssetCacheQuota() (evictedCount int, freedBytes int64) {
	if s == nil || s.store == nil {
		return 0, 0
	}
	maxBytes := jdLocalAssetCacheMaxBytes()
	if maxBytes <= 0 {
		return 0, 0
	}
	lowWatermark := int64(float64(maxBytes) * defaultJdLocalCacheLowWatermark)

	// 构建「已同步至云端」的安全可淘汰路径集合
	cloudBacked := make(map[string]bool)
	if assets, _, err := s.store.ListJdVisualAssets(model.JdVisualAssetFilter{}); err == nil {
		for _, it := range assets {
			if isHTTPURL(it.FileURL) {
				if p := s.resolveVisualAssetCachePath(it); p != "" {
					cloudBacked[filepath.Clean(p)] = true
				}
				if strings.TrimSpace(it.FilePath) != "" {
					cloudBacked[filepath.Clean(it.FilePath)] = true
				}
			}
		}
	}
	if skus, err := s.store.ListAllJdSkuMultiviews(); err == nil {
		skuRootBase := filepath.Join(s.store.DataDir(), "jd_sku_pool")
		for _, sku := range skus {
			if sku.Multiview != nil && isHTTPURL(sku.Multiview.URL) {
				skuDir := filepath.Join(skuRootBase, strconv.FormatInt(sku.ID, 10))
				base := filepath.Base(remoteBaseNameFromURL(sku.Multiview.URL, ""))
				if base != "" && base != "." && base != ".." {
					p := filepath.Clean(filepath.Join(skuDir, base))
					cloudBacked[p] = true
				}
				if ents, rErr := os.ReadDir(skuDir); rErr == nil {
					for _, ent := range ents {
						if !ent.IsDir() && strings.HasPrefix(ent.Name(), "multiview_") && !strings.HasSuffix(ent.Name(), ".tmp") {
							cloudBacked[filepath.Clean(filepath.Join(skuDir, ent.Name()))] = true
						}
					}
				}
			}
		}
	}

	type cacheEntry struct {
		path      string
		size      int64
		modTime   time.Time
		evictable bool
	}
	var entries []cacheEntry
	var totalBytes int64

	vaRoot := s.store.JdVisualAssetsDir()
	for _, kind := range []string{
		model.JdVisualAssetKindEnvSheet,
		model.JdVisualAssetKindPoseSingle,
		model.JdVisualAssetKindPersonaCard,
		model.JdVisualAssetKindColorHarmony,
	} {
		dir := filepath.Join(vaRoot, kind)
		_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			name := d.Name()
			if strings.HasSuffix(name, ".tmp") || strings.HasPrefix(name, ".") {
				return nil
			}
			info, iErr := d.Info()
			if iErr != nil {
				return nil
			}
			cleanP := filepath.Clean(p)
			sz := info.Size()
			totalBytes += sz
			entries = append(entries, cacheEntry{
				path:      cleanP,
				size:      sz,
				modTime:   info.ModTime(),
				evictable: cloudBacked[cleanP],
			})
			return nil
		})
	}

	skuPoolRoot := filepath.Join(s.store.DataDir(), "jd_sku_pool")
	if skuDirs, err := os.ReadDir(skuPoolRoot); err == nil {
		for _, sd := range skuDirs {
			if !sd.IsDir() {
				continue
			}
			subDir := filepath.Join(skuPoolRoot, sd.Name())
			files, fErr := os.ReadDir(subDir)
			if fErr != nil {
				continue
			}
			for _, f := range files {
				if f.IsDir() || !strings.HasPrefix(f.Name(), "multiview_") || strings.HasSuffix(f.Name(), ".tmp") {
					continue
				}
				info, iErr := f.Info()
				if iErr != nil {
					continue
				}
				cleanP := filepath.Clean(filepath.Join(subDir, f.Name()))
				sz := info.Size()
				totalBytes += sz
				entries = append(entries, cacheEntry{
					path:      cleanP,
					size:      sz,
					modTime:   info.ModTime(),
					evictable: cloudBacked[cleanP],
				})
			}
		}
	}

	if totalBytes <= maxBytes {
		return 0, 0
	}

	sort.Slice(entries, func(i, j int) bool {
		if !entries[i].modTime.Equal(entries[j].modTime) {
			return entries[i].modTime.Before(entries[j].modTime)
		}
		return entries[i].path < entries[j].path
	})

	for _, e := range entries {
		if totalBytes <= lowWatermark {
			break
		}
		if !e.evictable {
			continue
		}
		if os.Remove(e.path) == nil {
			totalBytes -= e.size
			freedBytes += e.size
			evictedCount++
			cleanupEmptyEnvGroupDir(filepath.Clean(vaRoot), filepath.Dir(e.path))
		}
	}
	return evictedCount, freedBytes
}

// CleanupExpiredJdDerivedDirs 清理过期的 composed_preview 与 jd/_staging 衍生缓存目录。
func (s *Server) CleanupExpiredJdDerivedDirs() (removedDirs int, freedBytes int64) {
	if s == nil || s.store == nil {
		return 0, 0
	}
	now := time.Now()
	cleanExpiredSubdirs := func(parentDir string, ttl time.Duration) {
		entries, err := os.ReadDir(parentDir)
		if err != nil {
			return
		}
		for _, ent := range entries {
			if !ent.IsDir() {
				continue
			}
			subPath := filepath.Join(parentDir, ent.Name())
			info, iErr := ent.Info()
			if iErr != nil {
				continue
			}
			latestMod := latestDirModTime(subPath, info.ModTime())
			if now.Sub(latestMod) > ttl {
				sz := calcPathSizeBytes(subPath)
				if os.RemoveAll(subPath) == nil {
					removedDirs++
					freedBytes += sz
				}
			}
		}
	}

	cleanExpiredSubdirs(filepath.Join(s.store.JdVisualAssetsDir(), "composed_preview"), jdComposedPreviewTTL())
	cleanExpiredSubdirs(filepath.Join(s.store.JdVisualAssetsDir(), "composed_preview_tmp"), jdComposedPreviewTTL())
	cleanExpiredSubdirs(filepath.Join(s.store.DataDir(), "jd", "_staging"), jdStagingTTL())

	// 清理超期未处理的 jd/<id>/composed/ 过程图目录，防止 18MB/篇 的构图中间图堆积占盘；
	// 注意：京东视频 5 秒重压依赖 composed/raw_clean.mp4 与 composed/video_recipe.json，绝对禁止误删！
	jdRoot := filepath.Join(s.store.DataDir(), "jd")
	if jdEntries, err := os.ReadDir(jdRoot); err == nil {
		composedTTL := jdComposedPreviewTTL()
		for _, ent := range jdEntries {
			if !ent.IsDir() || ent.Name() == "_staging" {
				continue
			}
			composedPath := filepath.Join(jdRoot, ent.Name(), "composed")
			info, sErr := os.Stat(composedPath)
			if sErr != nil || !info.IsDir() {
				continue
			}
			isProtectedVideo := false
			if cid, pErr := strconv.ParseInt(ent.Name(), 10, 64); pErr == nil && cid > 0 {
				if ct, gErr := s.store.GetJdContent(cid); gErr == nil && ct != nil && ct.BizType == "video" {
					isProtectedVideo = true
				}
			}
			subEntries, rErr := os.ReadDir(composedPath)
			if rErr != nil {
				continue
			}
			hasProtectedFile := false
			for _, sub := range subEntries {
				name := sub.Name()
				if name == "raw_clean.mp4" || name == "video_recipe.json" {
					hasProtectedFile = true
					break
				}
			}
			if isProtectedVideo || hasProtectedFile {
				// 仅清理除 raw_clean.mp4 与 video_recipe.json 以外的过期临时子项
				remainingProtected := 0
				for _, sub := range subEntries {
					name := sub.Name()
					if name == "raw_clean.mp4" || name == "video_recipe.json" {
						remainingProtected++
						continue
					}
					subPath := filepath.Join(composedPath, name)
					sInfo, iErr := sub.Info()
					if iErr != nil {
						remainingProtected++
						continue
					}
					modTime := sInfo.ModTime()
					if sub.IsDir() {
						modTime = latestDirModTime(subPath, modTime)
					}
					if now.Sub(modTime) > composedTTL {
						sz := calcPathSizeBytes(subPath)
						if os.RemoveAll(subPath) == nil {
							removedDirs++
							freedBytes += sz
						} else {
							remainingProtected++
						}
					} else {
						remainingProtected++
					}
				}
				if remainingProtected == 0 {
					_ = os.Remove(composedPath)
				}
				continue
			}
			if now.Sub(latestDirModTime(composedPath, info.ModTime())) > composedTTL {
				sz := calcPathSizeBytes(composedPath)
				if os.RemoveAll(composedPath) == nil {
					removedDirs++
					freedBytes += sz
				}
			}
		}
	}
	return removedDirs, freedBytes
}

func latestDirModTime(root string, fallback time.Time) time.Time {
	latest := fallback
	_ = filepath.WalkDir(root, func(_ string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if info, iErr := d.Info(); iErr == nil && info.ModTime().After(latest) {
			latest = info.ModTime()
		}
		return nil
	})
	return latest
}

func calcPathSizeBytes(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, iErr := d.Info(); iErr == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

// StartJdStorageMaintenanceLoop 启动后台缓存淘汰与衍生目录 TTL 巡检协程（每 6 小时执行一次）。
func (s *Server) StartJdStorageMaintenanceLoop(ctx context.Context) {
	if s == nil || s.store == nil {
		return
	}
	runOnce := func() {
		dirs, freedTTL := s.CleanupExpiredJdDerivedDirs()
		evicted, freedLRU := s.EnforceJdLocalAssetCacheQuota()
		if dirs > 0 || evicted > 0 {
			log.Printf("[jd-storage-maint] 清理超期缓存目录=%d (释放 %.2f MB), LRU淘汰=%d (释放 %.2f MB)",
				dirs, float64(freedTTL)/(1024*1024), evicted, float64(freedLRU)/(1024*1024))
		}
	}
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(15 * time.Second):
			runOnce()
		}
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				runOnce()
			}
		}
	}()
}

// SlimAndSyncJdStorageOptions 控制存量资产无损瘦身、冗余清理与补传上云的行为。
type SlimAndSyncJdStorageOptions struct {
	DryRun       bool `json:"dryRun"`
	CleanBackups bool `json:"cleanBackups"`
	SyncCloud    bool `json:"syncCloud"`
	EnforceQuota bool `json:"enforceQuota"`
}

// SlimAndSyncJdStorageResult 汇报存量瘦身与云端同步结果。
type SlimAndSyncJdStorageResult struct {
	DryRun                  bool     `json:"dryRun"`
	MultiviewConverted      int      `json:"multiviewConverted"`
	VisualAssetsConverted   int      `json:"visualAssetsConverted"`
	EnvStatsBackfilled      int      `json:"envStatsBackfilled"`
	RedundantDirsRemoved    int      `json:"redundantDirsRemoved"`
	BackupsArchivedAndClean int      `json:"backupsArchivedAndClean"`
	CloudSyncedAssets       int      `json:"cloudSyncedAssets"`
	CloudSyncedMultiviews   int      `json:"cloudSyncedMultiviews"`
	SkuRefsSynced           int      `json:"skuRefsSynced"`
	CloudSyncedPosts        int      `json:"cloudSyncedPosts"`
	LRUBytesFreed           int64    `json:"lruBytesFreed"`
	FreedBytes              int64    `json:"freedBytes"`
	FreedMB                 float64  `json:"freedMB"`
	CloudConfigured         bool     `json:"cloudConfigured"`
	CloudProvider           string   `json:"cloudProvider,omitempty"`
	Errors                  []string `json:"errors,omitempty"`
}

// SlimAndSyncJdStorage 对存量多视图、视觉资产、冗余目录、SQLite 备份执行一次性无损瘦身与云端补传。
func (s *Server) SlimAndSyncJdStorage(ctx context.Context, opts SlimAndSyncJdStorageOptions) (*SlimAndSyncJdStorageResult, error) {
	if s == nil || s.store == nil {
		return nil, fmt.Errorf("server/store 未初始化")
	}
	res := &SlimAndSyncJdStorageResult{DryRun: opts.DryRun}
	obj, _, configured, _ := s.ResolveEffectiveStorageConfig()
	res.CloudConfigured = configured && obj.Enabled
	if res.CloudConfigured {
		res.CloudProvider = obj.Provider
	}

	vaRoot := s.store.JdVisualAssetsDir()

	// 1. 清理冗余备份目录 (.backup_raw_pose_single, composed_preview) 与超期 _staging
	for _, dupDir := range []string{
		filepath.Join(vaRoot, ".backup_raw_pose_single"),
		filepath.Join(vaRoot, "composed_preview"),
	} {
		if st, err := os.Stat(dupDir); err == nil && st.IsDir() {
			sz := calcPathSizeBytes(dupDir)
			res.RedundantDirsRemoved++
			res.FreedBytes += sz
			if !opts.DryRun {
				if rErr := os.RemoveAll(dupDir); rErr != nil {
					res.Errors = append(res.Errors, fmt.Sprintf("清理目录 %s 失败: %v", dupDir, rErr))
				}
			}
		}
	}
	stagingDir := filepath.Join(s.store.DataDir(), "jd", "_staging")
	if entries, err := os.ReadDir(stagingDir); err == nil {
		now := time.Now()
		for _, ent := range entries {
			if !ent.IsDir() {
				continue
			}
			subPath := filepath.Join(stagingDir, ent.Name())
			info, iErr := ent.Info()
			if iErr != nil {
				continue
			}
			if now.Sub(latestDirModTime(subPath, info.ModTime())) > jdStagingTTL() {
				sz := calcPathSizeBytes(subPath)
				res.RedundantDirsRemoved++
				res.FreedBytes += sz
				if !opts.DryRun {
					_ = os.RemoveAll(subPath)
				}
			}
		}
	}

	// 2. 清理并压缩历史 SQLite 备份
	if opts.CleanBackups {
		dbPath := strings.TrimSpace(s.store.DBPath())
		if dbPath != "" {
			dataRoot := filepath.Dir(dbPath)
			dbBase := filepath.Base(dbPath)
			type bakCandidate struct {
				path    string
				size    int64
				modTime time.Time
			}
			var dbBackups []bakCandidate
			var extraCleanPaths []string

			if ents, err := os.ReadDir(dataRoot); err == nil {
				for _, ent := range ents {
					name := ent.Name()
					full := filepath.Join(dataRoot, name)
					if ent.IsDir() {
						continue
					}
					if strings.HasPrefix(name, dbBase+".bak.") {
						if strings.HasSuffix(name, ".db") {
							if info, iErr := ent.Info(); iErr == nil {
								dbBackups = append(dbBackups, bakCandidate{path: full, size: info.Size(), modTime: info.ModTime()})
							}
						} else if strings.HasSuffix(name, "-shm") || strings.HasSuffix(name, "-wal") {
							extraCleanPaths = append(extraCleanPaths, full)
						}
					}
				}
			}
			backupsDir := filepath.Join(dataRoot, "backups")
			if ents, err := os.ReadDir(backupsDir); err == nil {
				for _, ent := range ents {
					name := ent.Name()
					full := filepath.Join(backupsDir, name)
					if ent.IsDir() {
						if name == "jd_sku_pool_trimmed" {
							extraCleanPaths = append(extraCleanPaths, full)
						}
						continue
					}
					if strings.HasSuffix(name, ".db") {
						if info, iErr := ent.Info(); iErr == nil {
							dbBackups = append(dbBackups, bakCandidate{path: full, size: info.Size(), modTime: info.ModTime()})
						}
					} else if strings.HasSuffix(name, "-shm") || strings.HasSuffix(name, "-wal") {
						extraCleanPaths = append(extraCleanPaths, full)
					}
				}
			}
			if len(dbBackups) > 0 {
				sort.Slice(dbBackups, func(i, j int) bool {
					return dbBackups[i].modTime.After(dbBackups[j].modTime)
				})
				newest := dbBackups[0]
				for _, ep := range extraCleanPaths {
					sz := calcPathSizeBytes(ep)
					res.FreedBytes += sz
					res.BackupsArchivedAndClean++
					if !opts.DryRun {
						_ = os.RemoveAll(ep)
					}
				}
				if opts.DryRun {
					// 估算 gzip 后约保留 25% 体积
					res.FreedBytes += int64(float64(newest.size) * 0.72)
					for _, old := range dbBackups[1:] {
						res.FreedBytes += old.size
						res.BackupsArchivedAndClean++
					}
				} else {
					if gzPath, cErr := store.CompressAndRotateSQLiteBackup(newest.path, "", 0); cErr != nil {
						res.Errors = append(res.Errors, fmt.Sprintf("压缩最新备份 %s 失败: %v", newest.path, cErr))
					} else {
						if gzSt, sErr := os.Stat(gzPath); sErr == nil && newest.size > gzSt.Size() {
							res.FreedBytes += newest.size - gzSt.Size()
						}
						res.BackupsArchivedAndClean++
						for _, old := range dbBackups[1:] {
							if os.Remove(old.path) == nil {
								res.FreedBytes += old.size
								res.BackupsArchivedAndClean++
							}
						}
					}
				}
			}
		}
	}

	// 3. 存量 multiview_*.png -> JPEG (q=94) 瘦身
	skuPoolRoot := filepath.Join(s.store.DataDir(), "jd_sku_pool")
	skus, listErr := s.store.ListAllJdSkuMultiviews()
	if listErr != nil {
		res.Errors = append(res.Errors, fmt.Sprintf("读取 SKU 多视图列表失败: %v", listErr))
	} else {
		skuByID := make(map[int64]model.JdSkuPoolItem, len(skus))
		for _, sku := range skus {
			skuByID[sku.ID] = sku
		}
		// 扫描磁盘上的 multiview_*.png（同时覆盖 DB 记录中指向的 .png 和磁盘上的孤立 .png）
		if skuDirs, err := os.ReadDir(skuPoolRoot); err == nil {
			for _, sd := range skuDirs {
				if !sd.IsDir() {
					continue
				}
				skuID, _ := strconv.ParseInt(sd.Name(), 10, 64)
				dirPath := filepath.Join(skuPoolRoot, sd.Name())
				files, fErr := os.ReadDir(dirPath)
				if fErr != nil {
					continue
				}
				for _, f := range files {
					if f.IsDir() || !strings.HasPrefix(f.Name(), "multiview_") || !strings.HasSuffix(strings.ToLower(f.Name()), ".png") {
						continue
					}
					pngPath := filepath.Join(dirPath, f.Name())
					pngInfo, iErr := f.Info()
					if iErr != nil {
						continue
					}
					jpgName := replaceExtWithJPG(f.Name())
					jpgPath := filepath.Join(dirPath, jpgName)
					if opts.DryRun {
						res.MultiviewConverted++
						res.FreedBytes += int64(float64(pngInfo.Size()) * 0.90)
						continue
					}
					img, _, dErr := decodeImageFile(pngPath)
					if dErr != nil {
						res.Errors = append(res.Errors, fmt.Sprintf("解码多视图 %s 失败: %v", pngPath, dErr))
						continue
					}
					jpgBytes, eErr := encodePhotoAsHighQualityJPEG(img, DefaultJdPhotoJPEGQuality)
					if eErr != nil {
						res.Errors = append(res.Errors, fmt.Sprintf("编码多视图 %s 失败: %v", pngPath, eErr))
						continue
					}
					if wErr := writeFileAtomicBytes(jpgPath, jpgBytes); wErr != nil {
						res.Errors = append(res.Errors, fmt.Sprintf("写入多视图 %s 失败: %v", jpgPath, wErr))
						continue
					}
					if sku, ok := skuByID[skuID]; ok && sku.Multiview != nil {
						mvCopy := *sku.Multiview
						if strings.Contains(mvCopy.URL, f.Name()) {
							mvCopy.URL = strings.ReplaceAll(mvCopy.URL, f.Name(), jpgName)
						} else if strings.HasPrefix(mvCopy.URL, "/api/jd/graphic/sku-files/") && strings.HasSuffix(strings.ToLower(mvCopy.URL), ".png") {
							mvCopy.URL = mvCopy.URL[:len(mvCopy.URL)-4] + ".jpg"
						}
						if mvCopy.URL != sku.Multiview.URL {
							if uErr := s.store.UpdateJdSkuMultiview(skuID, &mvCopy); uErr != nil {
								res.Errors = append(res.Errors, fmt.Sprintf("更新 SKU %d 多视图 URL 失败: %v", skuID, uErr))
								continue
							}
							sku.Multiview = &mvCopy
							skuByID[skuID] = sku
						}
					}
					_ = os.Remove(pngPath)
					res.MultiviewConverted++
					if pngInfo.Size() > int64(len(jpgBytes)) {
						res.FreedBytes += pngInfo.Size() - int64(len(jpgBytes))
					}
				}
			}
		}

		// 若要求同步上云，并发补传未上云或需要补传的多视图（按京东 SKU 命名）
		if opts.SyncCloud && res.CloudConfigured {
			var pendingSkus []model.JdSkuPoolItem
			for id, sku := range skuByID {
				if sku.Multiview == nil || !strings.EqualFold(strings.TrimSpace(sku.Multiview.Status), "ready") {
					continue
				}
				if isHTTPURL(sku.Multiview.URL) && !strings.HasSuffix(strings.ToLower(strings.Split(sku.Multiview.URL, "?")[0]), ".png") {
					continue
				}
				sku.ID = id
				pendingSkus = append(pendingSkus, sku)
			}
			if opts.DryRun {
				for _, sku := range pendingSkus {
					localPath := s.resolveJdSkuMultiviewLocalPath(sku.ID, sku.Multiview.URL)
					if localPath == "" {
						skuDir := filepath.Join(skuPoolRoot, strconv.FormatInt(sku.ID, 10))
						if ents, rErr := os.ReadDir(skuDir); rErr == nil {
							for _, ent := range ents {
								if !ent.IsDir() && strings.HasPrefix(ent.Name(), "multiview_") && !strings.HasPrefix(ent.Name(), "multiview_failed_") && strings.HasSuffix(strings.ToLower(ent.Name()), ".jpg") {
									localPath = filepath.Join(skuDir, ent.Name())
									break
								}
							}
						}
					}
					if localPath != "" {
						res.CloudSyncedMultiviews++
					}
				}
			} else if len(pendingSkus) > 0 {
				var mvMu sync.Mutex
				var mvWg sync.WaitGroup
				mvSem := make(chan struct{}, 8)
				for _, sku := range pendingSkus {
					localPath := s.resolveJdSkuMultiviewLocalPath(sku.ID, sku.Multiview.URL)
					if localPath == "" {
						skuDir := filepath.Join(skuPoolRoot, strconv.FormatInt(sku.ID, 10))
						if ents, rErr := os.ReadDir(skuDir); rErr == nil {
							for _, ent := range ents {
								if !ent.IsDir() && strings.HasPrefix(ent.Name(), "multiview_") && !strings.HasPrefix(ent.Name(), "multiview_failed_") && strings.HasSuffix(strings.ToLower(ent.Name()), ".jpg") {
									localPath = filepath.Join(skuDir, ent.Name())
									break
								}
							}
						}
					}
					if localPath == "" {
						continue
					}
					mvWg.Add(1)
					mvSem <- struct{}{}
					go func(sk model.JdSkuPoolItem, lp string) {
						defer mvWg.Done()
						defer func() { <-mvSem }()
						raw, rErr := os.ReadFile(lp)
						if rErr != nil || len(raw) == 0 {
							return
						}
						ct := http.DetectContentType(raw)
						mvFolder, mvRelKey := s.resolveJdSkuMultiviewCloudLocation(sk.ID, sk.SkuID, filepath.Base(lp))
						finalURL, _, uploaded, uErr := s.uploadDeterministicJdObject(
							ctx, mvFolder, mvRelKey, ct, raw, sk.Multiview.URL,
						)
						if uErr != nil {
							mvMu.Lock()
							res.Errors = append(res.Errors, fmt.Sprintf("上传 SKU %s(%d) 多视图至云端失败: %v", sk.SkuID, sk.ID, uErr))
							mvMu.Unlock()
							return
						}
						if uploaded && finalURL != "" {
							mvCopy := *sk.Multiview
							mvCopy.URL = finalURL
							if dbErr := s.store.UpdateJdSkuMultiview(sk.ID, &mvCopy); dbErr != nil {
								mvMu.Lock()
								res.Errors = append(res.Errors, fmt.Sprintf("写回 SKU %d 云端多视图 URL 失败: %v", sk.ID, dbErr))
								mvMu.Unlock()
								return
							}
							mvMu.Lock()
							res.CloudSyncedMultiviews++
							mvMu.Unlock()
						}
					}(sku, localPath)
				}
				mvWg.Wait()
			}
		}

		// 3b. 并发补传存量本地参考图 (/api/jd/graphic/sku-files/{id}/...) 至云端对象存储（资产库/商品参考图/<SKU>/）
		if opts.SyncCloud && res.CloudConfigured {
			var pendingRefSkus []model.JdSkuPoolItem
			collectSkuLocalRefURLs := func(sk *model.JdSkuPoolItem) []string {
				seen := make(map[string]struct{})
				var out []string
				add := func(u string) {
					trimmed := strings.TrimSpace(u)
					if !strings.HasPrefix(trimmed, "/api/jd/graphic/sku-files/") {
						return
					}
					if _, ok := seen[trimmed]; ok {
						return
					}
					seen[trimmed] = struct{}{}
					out = append(out, trimmed)
				}
				add(sk.CoverURL)
				for _, u := range sk.MainImages {
					add(u)
				}
				for _, u := range sk.SkuImages {
					add(u)
				}
				for _, u := range sk.DetailImages {
					add(u)
				}
				if sk.ImageFilter != nil {
					for _, e := range sk.ImageFilter.Entries {
						add(e.URL)
					}
				}
				return out
			}
			for id, sku := range skuByID {
				sku.ID = id
				if len(collectSkuLocalRefURLs(&sku)) > 0 {
					pendingRefSkus = append(pendingRefSkus, sku)
				}
			}
			if opts.DryRun {
				for i := range pendingRefSkus {
					res.SkuRefsSynced += len(collectSkuLocalRefURLs(&pendingRefSkus[i]))
				}
			} else if len(pendingRefSkus) > 0 {
				var (
					refMu  sync.Mutex
					refWg  sync.WaitGroup
					refSem = make(chan struct{}, 8)
				)
				for _, sku := range pendingRefSkus {
					refWg.Add(1)
					refSem <- struct{}{}
					go func(sk model.JdSkuPoolItem) {
						defer refWg.Done()
						defer func() { <-refSem }()
						localURLs := collectSkuLocalRefURLs(&sk)
						if len(localURLs) == 0 {
							return
						}
						urlMap := make(map[string]string, len(localURLs))
						localFiles := make([]string, 0, len(localURLs))
						for _, origURL := range localURLs {
							rel := strings.TrimPrefix(origURL, "/api/jd/graphic/sku-files/")
							if qIdx := strings.IndexByte(rel, '?'); qIdx >= 0 {
								rel = rel[:qIdx]
							}
							parts := strings.SplitN(rel, "/", 2)
							if len(parts) != 2 {
								continue
							}
							idDir := strings.TrimSpace(parts[0])
							if idDir == "" {
								idDir = strconv.FormatInt(sk.ID, 10)
							}
							safeName := filepath.Base(parts[1])
							if safeName == "" || safeName == "." || safeName == ".." {
								continue
							}
							lp := filepath.Join(skuPoolRoot, idDir, safeName)
							raw, rErr := os.ReadFile(lp)
							if (rErr != nil || len(raw) == 0) && strings.HasSuffix(strings.ToLower(lp), ".png") {
								jpgLP := lp[:len(lp)-4] + ".jpg"
								if jb, jErr := os.ReadFile(jpgLP); jErr == nil && len(jb) > 0 {
									lp = jpgLP
									safeName = filepath.Base(jpgLP)
									raw = jb
									rErr = nil
								}
							}
							if rErr != nil || len(raw) == 0 {
								continue
							}
							ct := http.DetectContentType(raw)
							uploadedURL, uErr := s.uploadJdSkuRefToObjectStore(ctx, sk.ID, safeName, ct, raw, origURL)
							if uErr != nil {
								refMu.Lock()
								res.Errors = append(res.Errors, fmt.Sprintf("上传 SKU %s(%d) 参考图 %s 失败: %v", sk.SkuID, sk.ID, safeName, uErr))
								refMu.Unlock()
								continue
							}
							if isHTTPURL(uploadedURL) {
								urlMap[origURL] = uploadedURL
								localFiles = append(localFiles, lp)
							}
						}
						if len(urlMap) == 0 {
							return
						}
						replaceOne := func(raw string) string {
							trimmed := strings.TrimSpace(raw)
							if next, ok := urlMap[trimmed]; ok {
								return next
							}
							return raw
						}
						replaceSlice := func(in []string) []string {
							out := make([]string, len(in))
							for i, v := range in {
								out[i] = replaceOne(v)
							}
							return out
						}
						newCover := replaceOne(sk.CoverURL)
						newMain := replaceSlice(sk.MainImages)
						newSkuImgs := replaceSlice(sk.SkuImages)
						newDetail := replaceSlice(sk.DetailImages)
						var newFilter *model.JdSkuImageFilter
						if sk.ImageFilter != nil {
							cp := *sk.ImageFilter
							if len(sk.ImageFilter.Entries) > 0 {
								cp.Entries = make([]model.JdFilteredImageEntry, len(sk.ImageFilter.Entries))
								for i, ent := range sk.ImageFilter.Entries {
									ent.URL = replaceOne(ent.URL)
									cp.Entries[i] = ent
								}
							}
							newFilter = &cp
						}
						if dbErr := s.store.UpdateJdSkuImageURLs(sk.ID, newCover, newMain, newSkuImgs, newDetail, newFilter); dbErr != nil {
							refMu.Lock()
							res.Errors = append(res.Errors, fmt.Sprintf("写回 SKU %d 云端参考图 URL 失败: %v", sk.ID, dbErr))
							refMu.Unlock()
							return
						}
						if opts.EnforceQuota {
							for _, lp := range localFiles {
								if info, sErr := os.Stat(lp); sErr == nil && !info.IsDir() {
									if os.Remove(lp) == nil {
										refMu.Lock()
										res.FreedBytes += info.Size()
										refMu.Unlock()
									}
								}
							}
						}
						refMu.Lock()
						res.SkuRefsSynced += len(urlMap)
						refMu.Unlock()
					}(sku)
				}
				refWg.Wait()
			}
		}
	}

	// 4. 存量视觉资产 (env_sheet / persona_card) 瘦身 + 特征回填 + 同步上云
	assets, _, vaErr := s.store.ListJdVisualAssets(model.JdVisualAssetFilter{})
	if vaErr != nil {
		res.Errors = append(res.Errors, fmt.Sprintf("读取视觉资产列表失败: %v", vaErr))
	} else {
		snapshotDirty := false
		for i := range assets {
			it := assets[i]
			kind := strings.TrimSpace(it.AssetKind)
			if kind != model.JdVisualAssetKindEnvSheet && kind != model.JdVisualAssetKindPersonaCard {
				continue
			}
			fp := strings.TrimSpace(it.FilePath)
			if fp == "" {
				continue
			}
			ext := strings.ToLower(filepath.Ext(fp))
			isPNG := ext == ".png"
			meta := map[string]any{}
			if strings.TrimSpace(it.MetaJSON) != "" {
				_ = json.Unmarshal([]byte(it.MetaJSON), &meta)
			}
			needsEnvStats := kind == model.JdVisualAssetKindEnvSheet &&
				(strings.TrimSpace(fmt.Sprintf("%v", meta["dhash"])) == "" || meta["dhash"] == nil || meta["has_green_foliage_stat"] != true)

			if !isPNG && !needsEnvStats {
				continue
			}
			st, sErr := os.Stat(fp)
			if sErr != nil || st.IsDir() {
				continue
			}
			if opts.DryRun {
				if isPNG {
					res.VisualAssetsConverted++
					res.FreedBytes += int64(float64(st.Size()) * 0.90)
				}
				if needsEnvStats {
					res.EnvStatsBackfilled++
				}
				continue
			}

			img, _, dErr := decodeImageFile(fp)
			if dErr != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("解码视觉资产 %s (%s) 失败: %v", it.AssetUID, fp, dErr))
				continue
			}
			newFP := fp
			newURL := strings.TrimSpace(it.FileURL)
			var newBytesLen int64
			if isPNG {
				jpgBytes, eErr := encodePhotoAsHighQualityJPEG(img, DefaultJdPhotoJPEGQuality)
				if eErr != nil {
					res.Errors = append(res.Errors, fmt.Sprintf("编码视觉资产 %s 失败: %v", it.AssetUID, eErr))
					continue
				}
				newFP = strings.TrimSuffix(fp, filepath.Ext(fp)) + ".jpg"
				if wErr := writeFileAtomicBytes(newFP, jpgBytes); wErr != nil {
					res.Errors = append(res.Errors, fmt.Sprintf("写入视觉资产 %s 失败: %v", newFP, wErr))
					continue
				}
				newBytesLen = int64(len(jpgBytes))
				if strings.HasPrefix(newURL, "/api/jd/graphic/visual-assets/files/") && strings.HasSuffix(strings.ToLower(newURL), ".png") {
					newURL = newURL[:len(newURL)-4] + ".jpg"
				} else if newURL == "" {
					rel, relErr := filepath.Rel(filepath.Join(vaRoot, kind), newFP)
					if relErr == nil {
						segs := strings.Split(filepath.ToSlash(rel), "/")
						if len(segs) == 1 {
							newURL = buildVisualAssetFileURL(kind, segs[0])
						} else if len(segs) == 2 {
							newURL = buildVisualAssetGroupFileURL(kind, segs[0], segs[1])
						}
					}
				}
			}
			if kind == model.JdVisualAssetKindEnvSheet && needsEnvStats {
				dh, gr := computeEnvVisualStats(img)
				meta["dhash"] = dh
				meta["green_foliage_ratio"] = gr
				meta["has_green_foliage_stat"] = true
				res.EnvStatsBackfilled++
			}
			meta["file_path"] = newFP
			if _, hasImgPath := meta["image_path"]; hasImgPath {
				meta["image_path"] = newFP
			}
			if newURL != "" {
				meta["file_url"] = newURL
			}
			metaBytes, _ := json.Marshal(meta)
			if uErr := s.store.UpdateJdVisualAssetStorageMeta(it.ID, newFP, newURL, string(metaBytes)); uErr != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("更新视觉资产 %s 数据库失败: %v", it.AssetUID, uErr))
				continue
			}
			if isPNG && newFP != fp {
				_ = os.Remove(fp)
				res.VisualAssetsConverted++
				if st.Size() > newBytesLen {
					res.FreedBytes += st.Size() - newBytesLen
				}
			}
			assets[i].FilePath = newFP
			assets[i].FileURL = newURL
			assets[i].MetaJSON = string(metaBytes)
			snapshotDirty = true
		}

		// 若开启云端同步，并发补传 5 大板块视觉资产（图片类 + 素人骨相卡/机位光影纯文本 JSON）
		if opts.SyncCloud && res.CloudConfigured {
			jdAssetsPrefix := strings.Trim(s.ResolveEffectiveJdAssetsPrefix(), "/")
			var pendingIdx []int
			for i, it := range assets {
				fp := strings.TrimSpace(it.FilePath)
				cloudFolder := resolveJdVisualAssetCloudFolder(it.AssetKind)
				if fp == "" {
					metaObjKey := extractObjectKeyFromMetaJSON(it.MetaJSON)
					wantPrefix := jdAssetsPrefix + "/" + cloudFolder + "/"
					if metaObjKey != "" && strings.HasPrefix(metaObjKey, wantPrefix) {
						continue
					}
					pendingIdx = append(pendingIdx, i)
					continue
				}
				if isHTTPURL(it.FileURL) && !strings.HasSuffix(strings.ToLower(strings.Split(it.FileURL, "?")[0]), ".png") {
					continue
				}
				if st, sErr := os.Stat(fp); sErr == nil && !st.IsDir() {
					pendingIdx = append(pendingIdx, i)
				}
			}
			if opts.DryRun {
				res.CloudSyncedAssets = len(pendingIdx)
			} else if len(pendingIdx) > 0 {
				var mu sync.Mutex
				var wg sync.WaitGroup
				sem := make(chan struct{}, 8)
				for _, idx := range pendingIdx {
					it := assets[idx]
					wg.Add(1)
					sem <- struct{}{}
					go func(item model.JdVisualAssetItem) {
						defer wg.Done()
						defer func() { <-sem }()
						cloudFolder := resolveJdVisualAssetCloudFolder(item.AssetKind)
						if strings.TrimSpace(item.FilePath) == "" {
							raw := buildJdVisualAssetRuleJSON(item)
							ruleName := resolveJdVisualAssetRuleFilename(item)
							finalURL, objKey, uploaded, uErr := s.uploadDeterministicJdObject(
								ctx, cloudFolder, ruleName, "application/json; charset=utf-8", raw, "",
							)
							if uErr != nil {
								mu.Lock()
								res.Errors = append(res.Errors, fmt.Sprintf("上传视觉规则 %s 失败: %v", item.AssetUID, uErr))
								mu.Unlock()
								return
							}
							if !uploaded || finalURL == "" {
								return
							}
							meta := map[string]any{}
							if strings.TrimSpace(item.MetaJSON) != "" {
								_ = json.Unmarshal([]byte(item.MetaJSON), &meta)
							}
							meta["rule_url"] = finalURL
							meta["object_key"] = objKey
							metaBytes, _ := json.Marshal(meta)
							if dbErr := s.store.UpdateJdVisualAssetStorageMeta(item.ID, item.FilePath, item.FileURL, string(metaBytes)); dbErr != nil {
								mu.Lock()
								res.Errors = append(res.Errors, fmt.Sprintf("写回视觉规则 %s 元数据失败: %v", item.AssetUID, dbErr))
								mu.Unlock()
								return
							}
							mu.Lock()
							res.CloudSyncedAssets++
							snapshotDirty = true
							mu.Unlock()
							return
						}

						raw, rErr := os.ReadFile(item.FilePath)
						if rErr != nil || len(raw) == 0 {
							return
						}
						kindRoot := filepath.Clean(filepath.Join(vaRoot, item.AssetKind))
						rel, relErr := filepath.Rel(kindRoot, filepath.Clean(item.FilePath))
						if relErr != nil || strings.HasPrefix(rel, "..") {
							rel = filepath.Base(item.FilePath)
						}
						ct := http.DetectContentType(raw)
						finalURL, objKey, uploaded, uErr := s.uploadDeterministicJdObject(
							ctx, cloudFolder, filepath.ToSlash(rel), ct, raw, item.FileURL,
						)
						if uErr != nil {
							mu.Lock()
							res.Errors = append(res.Errors, fmt.Sprintf("上传视觉资产 %s 失败: %v", item.AssetUID, uErr))
							mu.Unlock()
							return
						}
						if !uploaded || finalURL == "" {
							return
						}
						meta := map[string]any{}
						if strings.TrimSpace(item.MetaJSON) != "" {
							_ = json.Unmarshal([]byte(item.MetaJSON), &meta)
						}
						meta["file_url"] = finalURL
						meta["object_key"] = objKey
						if rule, ok := meta["rule"].(map[string]any); ok {
							rule["file_url"] = finalURL
						}
						metaBytes, _ := json.Marshal(meta)
						if dbErr := s.store.UpdateJdVisualAssetStorageMeta(item.ID, item.FilePath, finalURL, string(metaBytes)); dbErr != nil {
							mu.Lock()
							res.Errors = append(res.Errors, fmt.Sprintf("写回视觉资产 %s 云端 URL 失败: %v", item.AssetUID, dbErr))
							mu.Unlock()
							return
						}
						mu.Lock()
						res.CloudSyncedAssets++
						snapshotDirty = true
						mu.Unlock()
					}(it)
				}
				wg.Wait()
			}
		}

		if !opts.DryRun && snapshotDirty {
			if _, snapErr := s.store.RefreshJdVisualAssetsSnapshot(); snapErr != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("重建视觉资产快照失败: %v", snapErr))
			}
		}
	}

	// 5. 存量图文成片同步上云（按 <jdPrefix>/<日期>/<标题>/1..4.jpg + 文案.txt 归档）
	if opts.SyncCloud && res.CloudConfigured {
		posts, pErr := s.store.ListJdContentsScoped("graphic", "", "", "", "", 0, 0)
		if pErr != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("读取图文成片列表失败: %v", pErr))
		} else {
			for _, post := range posts {
				hasUnbacked := false
				for _, mf := range post.MediaFiles {
					if !isHTTPURL(mf.URL) {
						hasUnbacked = true
						break
					}
				}
				if !hasUnbacked || len(post.MediaFiles) == 0 {
					continue
				}
				itemDir := filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(post.ID, 10))
				if opts.DryRun {
					validCnt := 0
					for _, mf := range post.MediaFiles {
						if isHTTPURL(mf.URL) {
							continue
						}
						name := filepath.Base(strings.TrimSpace(mf.StoredName))
						if name == "" {
							name = filepath.Base(strings.TrimSpace(mf.Name))
						}
						if name == "" {
							continue
						}
						if st, sErr := os.Stat(filepath.Join(itemDir, name)); sErr == nil && !st.IsDir() {
							validCnt++
						}
					}
					if validCnt > 0 {
						res.CloudSyncedPosts++
					}
					continue
				}
				nextFiles := make([]model.JdMediaFile, 0, len(post.MediaFiles))
				postUpdated := false
				for idx, mf := range post.MediaFiles {
					if isHTTPURL(mf.URL) {
						nextFiles = append(nextFiles, mf)
						continue
					}
					localName := filepath.Base(strings.TrimSpace(mf.StoredName))
					if localName == "" {
						localName = filepath.Base(strings.TrimSpace(mf.Name))
					}
					if localName == "" {
						nextFiles = append(nextFiles, mf)
						continue
					}
					raw, rErr := os.ReadFile(filepath.Join(itemDir, localName))
					if rErr != nil || len(raw) == 0 {
						nextFiles = append(nextFiles, mf)
						continue
					}
					ext := strings.ToLower(filepath.Ext(localName))
					if ext == "" {
						ext = ".jpg"
					}
					cloudName := fmt.Sprintf("%d%s", idx+1, ext)
					ct := strings.TrimSpace(mf.MimeType)
					if ct == "" {
						ct = http.DetectContentType(raw)
					}
					finalURL, uErr := s.uploadJdPostObject(ctx, post, cloudName, ct, raw, mf.URL)
					if uErr != nil {
						res.Errors = append(res.Errors, fmt.Sprintf("上传图文稿件 %d (%s) 失败: %v", post.ID, cloudName, uErr))
						nextFiles = append(nextFiles, mf)
						continue
					}
					mf.Name = cloudName
					mf.URL = finalURL
					nextFiles = append(nextFiles, mf)
					postUpdated = true
				}
				if postUpdated {
					if cErr := s.syncJdPostCopyTxt(ctx, post, itemDir); cErr != nil {
						res.Errors = append(res.Errors, fmt.Sprintf("上传图文稿件 %d 文案.txt 失败: %v", post.ID, cErr))
					}
					coverURL := post.CoverURL
					if len(nextFiles) > 0 && strings.TrimSpace(nextFiles[0].URL) != "" {
						coverURL = nextFiles[0].URL
					}
					if dbErr := s.store.UpdateJdMediaFiles(post.ID, coverURL, nextFiles); dbErr != nil {
						res.Errors = append(res.Errors, fmt.Sprintf("写回图文稿件 %d 云端 URL 失败: %v", post.ID, dbErr))
						continue
					}
					res.CloudSyncedPosts++
				}
			}
		}
	}

	if !opts.DryRun && opts.EnforceQuota {
		if res.CloudConfigured {
			for _, bizT := range []string{"graphic", "video"} {
				if allPosts, pErr := s.store.ListJdContentsScoped(bizT, "", "", "", "", 0, 0); pErr == nil {
					for _, post := range allPosts {
						if len(post.MediaFiles) == 0 {
							continue
						}
						allBacked := true
						for _, mf := range post.MediaFiles {
							if !isHTTPURL(mf.URL) {
								allBacked = false
								break
							}
						}
						if !allBacked {
							continue
						}
						itemDir := filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(post.ID, 10))
						for _, mf := range post.MediaFiles {
							for _, cand := range []string{
								filepath.Base(strings.TrimSpace(mf.StoredName)),
								filepath.Base(strings.TrimSpace(mf.Name)),
							} {
								if cand == "" || cand == "." || cand == ".." {
									continue
								}
								fp := filepath.Join(itemDir, cand)
								if info, sErr := os.Stat(fp); sErr == nil && !info.IsDir() {
									if os.Remove(fp) == nil {
										res.FreedBytes += info.Size()
									}
								}
							}
						}
						for _, extraName := range []string{"01.jpg", "02.jpg", "03.jpg", "04.jpg", "1.jpg", "2.jpg", "3.jpg", "4.jpg", "文案.txt", "video.mp4", "cover.jpg", "subtitles.vtt"} {
							fp := filepath.Join(itemDir, extraName)
							if info, sErr := os.Stat(fp); sErr == nil && !info.IsDir() {
								if os.Remove(fp) == nil {
									res.FreedBytes += info.Size()
								}
							}
						}
					}
				}
			}
		}
		_, freedLRU := s.EnforceJdLocalAssetCacheQuota()
		res.LRUBytesFreed = freedLRU
		res.FreedBytes += freedLRU
	}
	res.FreedMB = float64(res.FreedBytes) / (1024 * 1024)
	return res, nil
}
