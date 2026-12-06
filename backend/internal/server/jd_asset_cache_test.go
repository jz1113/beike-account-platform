package server

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	yuntuembed "beike.local/cloud/src/backend/embed"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

type memoryObjectStore struct {
	mu      sync.Mutex
	objects map[string][]byte
	deleted []string
}

func newMemoryObjectStore() *memoryObjectStore {
	return &memoryObjectStore{objects: make(map[string][]byte)}
}

func (m *memoryObjectStore) Put(_ context.Context, _ yuntuembed.ObjectStorageConfig, key, _ string, body []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make([]byte, len(body))
	copy(cp, body)
	m.objects[strings.TrimPrefix(key, "/")] = cp
	return nil
}

func (m *memoryObjectStore) Get(_ context.Context, _ yuntuembed.ObjectStorageConfig, key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.objects[strings.TrimPrefix(key, "/")]
	if !ok {
		return nil, os.ErrNotExist
	}
	cp := make([]byte, len(b))
	copy(cp, b)
	return cp, nil
}

func (m *memoryObjectStore) Delete(_ context.Context, _ yuntuembed.ObjectStorageConfig, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := strings.TrimPrefix(key, "/")
	delete(m.objects, k)
	m.deleted = append(m.deleted, k)
	return nil
}

func makeNoisyTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x*7 + y*13) % 255),
				G: uint8((x*3 + y*19 + 80) % 255),
				B: uint8((x*11 + y*5) % 255),
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png failed: %v", err)
	}
	return buf.Bytes()
}

func TestSlimAndSyncJdStorageAndLocalLRUCache(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	memStore := newMemoryObjectStore()
	t.Cleanup(yuntuembed.SwapObjectStoreForTest(memStore))

	// 1. 准备测试用户与冗余目录 / 历史未压缩备份
	adminUser, err := st.CreateUser(model.User{
		Username: "jd_slim_admin",
		Nickname: "管理员",
		Role:     "admin",
		Status:   1,
	}, "Pass123456!")
	if err != nil {
		t.Fatalf("create admin failed: %v", err)
	}
	adminTok := makeAuthToken(t, secret, adminUser)

	vaRoot := st.JdVisualAssetsDir()
	backupRawDir := filepath.Join(vaRoot, ".backup_raw_pose_single")
	if err := os.MkdirAll(backupRawDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(backupRawDir, "old.png"), makeNoisyTestPNG(t, 64, 64), 0o644)

	dbDir := filepath.Dir(st.DBPath())
	dbBase := filepath.Base(st.DBPath())
	bak1 := filepath.Join(dbDir, dbBase+".bak.20261201-100000.db")
	bak2 := filepath.Join(dbDir, dbBase+".bak.20261204-100000.db")
	_ = os.WriteFile(bak1, bytes.Repeat([]byte("OLD_DB_DATA_"), 512), 0o644)
	_ = os.WriteFile(bak2, bytes.Repeat([]byte("NEW_DB_DATA_"), 512), 0o644)
	oldTime := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(bak1, oldTime, oldTime)

	// 2. 写入存量 PNG 视觉资产（env_sheet + 未上云本地 pose_single）与 PNG multiview
	envPNGPath := filepath.Join(vaRoot, "env_sheet", "ENV-SLIM-001", "ENV-SLIM-001_01.png")
	posePNGPath := filepath.Join(vaRoot, "pose_single", "POSE-LOCAL-ONLY.png")
	envBytes := makeNoisyTestPNG(t, 480, 640)
	poseBytes := makeNoisyTestPNG(t, 320, 480)
	if err := writeFileAtomicBytes(envPNGPath, envBytes); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomicBytes(posePNGPath, poseBytes); err != nil {
		t.Fatal(err)
	}

	if _, _, err := st.UpsertJdVisualAssetsBatch([]model.JdVisualAssetItem{
		{
			AssetUID:     "env:ENV-SLIM-001_01",
			AssetKind:    model.JdVisualAssetKindEnvSheet,
			Title:        "户外山径",
			Slot:         "ENV_CLEAN",
			SceneGroupID: "ENV-SLIM-001",
			ViewIndex:    1,
			CatL3:        "冲锋衣裤",
			ProductMode:  "wearable",
			MetaJSON:     `{"id":"env-001-01","asset_uid":"env:ENV-SLIM-001_01","scene_group_id":"ENV-SLIM-001","view_index":1}`,
			FilePath:     envPNGPath,
			FileURL:      "/api/jd/graphic/visual-assets/files/env_sheet/ENV-SLIM-001/ENV-SLIM-001_01.png",
			Enabled:      true,
		},
		{
			AssetUID:    "pose:POSE-LOCAL-ONLY",
			AssetKind:   model.JdVisualAssetKindPoseSingle,
			Title:       "纯本地保护线稿",
			Slot:        "FULL_BODY",
			CatL3:       "冲锋衣裤",
			ProductMode: "wearable",
			MetaJSON:    `{"id":"pose-local","asset_uid":"pose:POSE-LOCAL-ONLY"}`,
			FilePath:    posePNGPath,
			FileURL:     "/api/jd/graphic/visual-assets/files/pose_single/POSE-LOCAL-ONLY.png",
			Enabled:     true,
		},
	}); err != nil {
		t.Fatalf("upsert visual assets failed: %v", err)
	}

	skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:   "SKU-SLIM-001",
		SkuName: "测试冲锋衣",
		CatL3:   "冲锋衣裤",
	})
	if err != nil {
		t.Fatalf("create sku failed: %v", err)
	}
	mvDir := filepath.Join(st.DataDir(), "jd_sku_pool", strconvInt64(skuID))
	mvPNGPath := filepath.Join(mvDir, "multiview_deadbeef.png")
	if err := writeFileAtomicBytes(mvPNGPath, makeNoisyTestPNG(t, 640, 360)); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateJdSkuMultiview(skuID, &model.JdSkuMultiview{
		Status: "ready",
		URL:    "/api/jd/graphic/sku-files/" + strconvInt64(skuID) + "/multiview_deadbeef.png",
	}); err != nil {
		t.Fatal(err)
	}

	// 3. 配置服务端对象存储（先仅开启本地瘦身+清理备份验证）
	resSlim, err := srv.SlimAndSyncJdStorage(context.Background(), SlimAndSyncJdStorageOptions{
		CleanBackups: true,
		SyncCloud:    false,
		EnforceQuota: false,
	})
	if err != nil {
		t.Fatalf("SlimAndSyncJdStorage failed: %v", err)
	}
	if resSlim.MultiviewConverted != 1 || resSlim.VisualAssetsConverted != 1 || resSlim.EnvStatsBackfilled != 1 || resSlim.RedundantDirsRemoved < 1 {
		t.Fatalf("unexpected slim result: %+v", resSlim)
	}
	if _, statErr := os.Stat(backupRawDir); !os.IsNotExist(statErr) {
		t.Fatalf(".backup_raw_pose_single should be deleted")
	}
	if _, statErr := os.Stat(bak1); !os.IsNotExist(statErr) {
		t.Fatalf("older backup bak1 should be deleted")
	}
	if _, statErr := os.Stat(bak2 + ".gz"); statErr != nil {
		t.Fatalf("newest backup should be compressed to .gz: %v", statErr)
	}
	envJPGPath := filepath.Join(vaRoot, "env_sheet", "ENV-SLIM-001", "ENV-SLIM-001_01.jpg")
	if _, statErr := os.Stat(envJPGPath); statErr != nil {
		t.Fatalf("env_sheet should be converted to .jpg: %v", statErr)
	}
	if _, statErr := os.Stat(envPNGPath); !os.IsNotExist(statErr) {
		t.Fatalf("old env_sheet .png should be deleted after conversion")
	}
	// 校验数据库与快照已更新为 .jpg 与 dhash
	updatedEnv, err := st.GetJdVisualAssetByUID("env:ENV-SLIM-001_01")
	if err != nil || updatedEnv == nil || !strings.HasSuffix(updatedEnv.FilePath, ".jpg") {
		t.Fatalf("DB env_sheet path not updated: %+v err=%v", updatedEnv, err)
	}
	snapRaw, err := os.ReadFile(st.JdVisualAssetsSnapshotPath())
	if err != nil {
		t.Fatal(err)
	}
	var snap model.JdVisualAssetSnapshot
	if err := json.Unmarshal(snapRaw, &snap); err != nil || len(snap.EnvSheets) != 1 || snap.EnvSheets[0].DHash == "" || !snap.EnvSheets[0].HasGreenFoliageStat {
		t.Fatalf("snapshot missing precomputed env stats: %+v err=%v", snap.EnvSheets, err)
	}

	// 4. 开启对象存储配置，同步上云（验证仅将已上云资产纳入淘汰，再手动模拟纯本地 vs 已上云的 LRU 淘汰）
	if err := st.SavePlatformStorageConfig(store.PlatformStorageConfig{
		Enabled:         true,
		PersistResults:  true,
		Provider:        "tos",
		Region:          "cn-beijing",
		Endpoint:        "https://tos-s3-cn-beijing.volces.com",
		BucketName:      "test-bucket",
		PublicDomain:    "https://cdn.example.com",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
		JdPrefix:        "jd-graphic/",
	}); err != nil {
		t.Fatalf("save storage config failed: %v", err)
	}

	resCloud, err := srv.SlimAndSyncJdStorage(context.Background(), SlimAndSyncJdStorageOptions{
		SyncCloud:    true,
		EnforceQuota: false,
	})
	if err != nil {
		t.Fatalf("cloud sync failed: %v", err)
	}
	if resCloud.CloudSyncedAssets != 2 || resCloud.CloudSyncedMultiviews != 1 {
		t.Fatalf("unexpected cloud sync counts: %+v", resCloud)
	}

	// 改写 pose_single 为“纯本地未上云”，并把缓存上限调到极小 (1MB) 触发 LRU 淘汰
	// 写入一个较大的伪造本地填充确保总大小 > 1MB，验证仅已上云的 env_sheet & multiview 可被淘汰，而未上云 pose 永不被删！
	if err := st.UpdateJdVisualAssetStorageMeta(
		func() int64 {
			it, _ := st.GetJdVisualAssetByUID("pose:POSE-LOCAL-ONLY")
			return it.ID
		}(),
		posePNGPath,
		"/api/jd/graphic/visual-assets/files/pose_single/POSE-LOCAL-ONLY.png",
		`{"id":"pose-local","asset_uid":"pose:POSE-LOCAL-ONLY"}`,
	); err != nil {
		t.Fatal(err)
	}
	bigBuf := make([]byte, 900*1024)
	_ = writeFileAtomicBytes(envJPGPath, bigBuf)
	mvJPGPath := filepath.Join(mvDir, "multiview_deadbeef.jpg")
	_ = writeFileAtomicBytes(mvJPGPath, bigBuf)
	oldMod := time.Now().Add(-2 * time.Hour)
	_ = os.Chtimes(envJPGPath, oldMod, oldMod)
	_ = os.Chtimes(mvJPGPath, oldMod, oldMod)
	t.Setenv("JD_LOCAL_ASSET_CACHE_MAX_MB", "1")

	evicted, freed := srv.EnforceJdLocalAssetCacheQuota()
	if evicted < 2 || freed <= 0 {
		t.Fatalf("expected cloud-backed files to be evicted under 1MB quota, got evicted=%d freed=%d", evicted, freed)
	}
	if _, statErr := os.Stat(posePNGPath); statErr != nil {
		t.Fatalf("unbacked local pose file must NEVER be evicted: %v", statErr)
	}
	if _, statErr := os.Stat(envJPGPath); !os.IsNotExist(statErr) {
		t.Fatalf("cloud-backed envJPGPath should have been evicted")
	}

	// 5. 验证静态读取路由在本地已被淘汰时返回 302 重定向到云端 URL
	h := srv.Handler()
	reqVA := httptest.NewRequest(http.MethodGet, "/api/jd/graphic/visual-assets/files/env_sheet/ENV-SLIM-001/ENV-SLIM-001_01.png", nil)
	reqVA.Header.Set("Authorization", "Bearer "+adminTok)
	recVA := httptest.NewRecorder()
	h.ServeHTTP(recVA, reqVA)
	if recVA.Code != http.StatusFound || !strings.HasPrefix(recVA.Header().Get("Location"), "https://cdn.example.com/") {
		t.Fatalf("expected 302 redirect to CDN for evicted visual asset, got %d loc=%q", recVA.Code, recVA.Header().Get("Location"))
	}

	reqMV := httptest.NewRequest(http.MethodGet, "/api/jd/graphic/sku-files/"+strconvInt64(skuID)+"/multiview_deadbeef.png", nil)
	reqMV.Header.Set("Authorization", "Bearer "+adminTok)
	recMV := httptest.NewRecorder()
	h.ServeHTTP(recMV, reqMV)
	if recMV.Code != http.StatusFound || !strings.HasPrefix(recMV.Header().Get("Location"), "https://cdn.example.com/") {
		t.Fatalf("expected 302 redirect to CDN for evicted multiview, got %d loc=%q", recMV.Code, recMV.Header().Get("Location"))
	}

	// 6. 验证冷缓存自动从云端回源拉回本地
	// 还原真实 JPEG 内容到 memoryObjectStore，确保 EnsureVisualAssetLocal / EnsureJdSkuMultiviewLocal 能正常拉回
	cloudEnv, _ := st.GetJdVisualAssetByUID("env:ENV-SLIM-001_01")
	restoredEnvPath, err := srv.EnsureVisualAssetLocal(context.Background(), *cloudEnv)
	if err != nil || restoredEnvPath == "" {
		t.Fatalf("EnsureVisualAssetLocal failed: path=%q err=%v", restoredEnvPath, err)
	}
	if _, statErr := os.Stat(restoredEnvPath); statErr != nil {
		t.Fatalf("restored env file missing: %v", statErr)
	}
	skuItem, _ := st.GetJdSkuPoolItem(skuID)
	restoredMVPath := srv.EnsureJdSkuMultiviewLocal(context.Background(), skuID, skuItem.Multiview.URL)
	if restoredMVPath == "" {
		t.Fatalf("EnsureJdSkuMultiviewLocal returned empty path")
	}
	if _, statErr := os.Stat(restoredMVPath); statErr != nil {
		t.Fatalf("restored multiview file missing: %v", statErr)
	}

	// 7. 验证存量图文稿件（01..04.jpg）同步上云：自动归档为 产出图文内容/<日期>/<标题>/1..4.jpg + 文案.txt
	postID, err := st.SaveJdContent(model.JdContentItem{
		BizType:     "graphic",
		SkuPoolID:   skuID,
		SkuID:       "SKU-SLIM-001",
		AssignDate:  "2026-12-05",
		ProductName: "测试冲锋衣",
		Title:       "秋冬徒步百搭/冲锋衣实测",
		BodyText:    "\u3000\u3000上身防风保暖体验很赞。",
		CoverURL:    "/api/jd/files/1/01.jpg",
		MediaFiles: []model.JdMediaFile{
			{Name: "01.jpg", StoredName: "01.jpg", URL: "/api/jd/files/1/01.jpg", MimeType: "image/jpeg", Size: 10},
			{Name: "02.jpg", StoredName: "02.jpg", URL: "/api/jd/files/1/02.jpg", MimeType: "image/jpeg", Size: 10},
			{Name: "03.jpg", StoredName: "03.jpg", URL: "/api/jd/files/1/03.jpg", MimeType: "image/jpeg", Size: 10},
			{Name: "04.jpg", StoredName: "04.jpg", URL: "/api/jd/files/1/04.jpg", MimeType: "image/jpeg", Size: 10},
		},
		AuditStatus: "pending",
	})
	if err != nil {
		t.Fatalf("save post failed: %v", err)
	}
	postDir := filepath.Join(st.DataDir(), "jd", strconvInt64(postID))
	if err := os.MkdirAll(postDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 4; i++ {
		_ = os.WriteFile(filepath.Join(postDir, "0"+strconvInt64(int64(i))+".jpg"), makeNoisyTestPNG(t, 64, 64), 0o644)
	}
	if err := st.SavePlatformStorageConfig(store.PlatformStorageConfig{
		Enabled:         true,
		PersistResults:  true,
		Provider:        "tos",
		Region:          "cn-beijing",
		Endpoint:        "https://tos-s3-cn-beijing.volces.com",
		BucketName:      "jdtw",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
		JdPrefix:        "产出图文内容/",
		JdAssetsPrefix:  "资产库/",
	}); err != nil {
		t.Fatal(err)
	}
	resPostSync, err := srv.SlimAndSyncJdStorage(context.Background(), SlimAndSyncJdStorageOptions{
		SyncCloud:    true,
		EnforceQuota: false,
	})
	if err != nil {
		t.Fatalf("post cloud sync failed: %v", err)
	}
	if resPostSync.CloudSyncedPosts != 1 {
		t.Fatalf("expected CloudSyncedPosts=1, got %+v", resPostSync)
	}
	expectedPrefix := "产出图文内容/" + time.Now().In(store.ShanghaiTZ).Format("2006-01-02") + "/秋冬徒步百搭_冲锋衣实测/"
	memStore.mu.Lock()
	for _, fn := range []string{"1.jpg", "2.jpg", "3.jpg", "4.jpg", "文案.txt"} {
		if len(memStore.objects[expectedPrefix+fn]) == 0 {
			memStore.mu.Unlock()
			t.Fatalf("missing uploaded post object %q", expectedPrefix+fn)
		}
	}
	if len(memStore.objects["资产库/商品多视图/SKU-SLIM-001.jpg"]) == 0 {
		memStore.mu.Unlock()
		t.Fatalf("missing SKU-named multiview object under 资产库/商品多视图/")
	}
	if len(memStore.objects["资产库/实景空镜组/ENV-SLIM-001/ENV-SLIM-001_01.jpg"]) == 0 {
		memStore.mu.Unlock()
		t.Fatalf("missing env_sheet under 资产库/实景空镜组/")
	}
	copyTxt := string(memStore.objects[expectedPrefix+"文案.txt"])
	memStore.mu.Unlock()
	if !strings.Contains(copyTxt, "秋冬徒步百搭/冲锋衣实测") || !strings.Contains(copyTxt, "上身防风保暖体验很赞。") {
		t.Fatalf("unexpected 文案.txt content: %q", copyTxt)
	}
	syncedPost, err := st.GetJdContent(postID)
	if err != nil || syncedPost == nil || len(syncedPost.MediaFiles) != 4 {
		t.Fatalf("synced post media files must stay 4, got %+v err=%v", syncedPost, err)
	}
	if syncedPost.MediaFiles[0].Name != "1.jpg" || syncedPost.MediaFiles[0].StoredName != "01.jpg" || !strings.HasPrefix(syncedPost.MediaFiles[0].URL, "https://jdtw.tos-cn-beijing.volces.com/") {
		t.Fatalf("unexpected synced mediaFile[0]: %+v", syncedPost.MediaFiles[0])
	}

	// 8. 验证开启云存储且 EnforceQuota=true 时清理已上云图文本地副本（保留 recipe_meta.json）、302 云端跳转及超期 composed/ 清理
	recipePath := filepath.Join(postDir, "recipe_meta.json")
	_ = os.WriteFile(recipePath, []byte(`{"version":"4.0.0"}`), 0o644)
	composedDir := filepath.Join(postDir, "composed")
	_ = os.MkdirAll(composedDir, 0o755)
	expiredShot := filepath.Join(composedDir, "shot_01_scene.png")
	_ = os.WriteFile(expiredShot, makeNoisyTestPNG(t, 32, 32), 0o644)
	expiredAt := time.Now().Add(-72 * time.Hour)
	_ = os.Chtimes(expiredShot, expiredAt, expiredAt)
	_ = os.Chtimes(composedDir, expiredAt, expiredAt)

	if _, err := srv.SlimAndSyncJdStorage(context.Background(), SlimAndSyncJdStorageOptions{
		SyncCloud:    true,
		EnforceQuota: true,
	}); err != nil {
		t.Fatalf("EnforceQuota post cleanup failed: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(postDir, "01.jpg")); !os.IsNotExist(statErr) {
		t.Fatalf("expected local 01.jpg to be removed after cloud sync & EnforceQuota")
	}
	if _, statErr := os.Stat(recipePath); statErr != nil {
		t.Fatalf("recipe_meta.json must be preserved after local media cleanup: %v", statErr)
	}
	if removed, freedC := srv.CleanupExpiredJdDerivedDirs(); removed < 1 || freedC <= 0 {
		t.Fatalf("expected expired jd/%d/composed to be cleaned, got removed=%d freed=%d", postID, removed, freedC)
	}
	if _, statErr := os.Stat(composedDir); !os.IsNotExist(statErr) {
		t.Fatalf("expected expired composed dir to be removed")
	}
	reqPostFile := httptest.NewRequest(http.MethodGet, "/api/jd/files/"+strconvInt64(postID)+"/01.jpg", nil)
	reqPostFile.Header.Set("Authorization", "Bearer "+adminTok)
	recPostFile := httptest.NewRecorder()
	h.ServeHTTP(recPostFile, reqPostFile)
	if recPostFile.Code != http.StatusFound || !strings.HasPrefix(recPostFile.Header().Get("Location"), "https://jdtw.tos-cn-beijing.volces.com/") {
		t.Fatalf("expected 302 redirect to TOS for cleaned post image, got %d loc=%q", recPostFile.Code, recPostFile.Header().Get("Location"))
	}

	// 9. 验证 48h 定时清理不会误删视频 5 秒重压所需的 raw_clean.mp4 与 video_recipe.json，且会清理过期 composed_preview_tmp
	vidID, vErr := st.SaveJdContent(model.JdContentItem{
		BizType:     "video",
		SkuID:       "10088990011",
		ProductName: "测试冲锋衣视频",
		Title:       "视频净片保护回归测试",
		SlotIndex:   1,
		AuditStatus: "approved",
		OrgID:       1,
	})
	if vErr != nil {
		t.Fatalf("save video content failed: %v", vErr)
	}
	vidComposed := filepath.Join(st.DataDir(), "jd", strconvInt64(vidID), "composed")
	_ = os.MkdirAll(vidComposed, 0o755)
	rawClean := filepath.Join(vidComposed, "raw_clean.mp4")
	vidRecipe := filepath.Join(vidComposed, "video_recipe.json")
	staleTmpFile := filepath.Join(vidComposed, "tmp_frame.png")
	_ = os.WriteFile(rawClean, []byte("fake-raw-mp4"), 0o644)
	_ = os.WriteFile(vidRecipe, []byte(`{"audioMode":"voiceover"}`), 0o644)
	_ = os.WriteFile(staleTmpFile, []byte("stale-tmp"), 0o644)
	_ = os.Chtimes(rawClean, expiredAt, expiredAt)
	_ = os.Chtimes(vidRecipe, expiredAt, expiredAt)
	_ = os.Chtimes(staleTmpFile, expiredAt, expiredAt)
	_ = os.Chtimes(vidComposed, expiredAt, expiredAt)

	expiredTmpPreview := filepath.Join(st.JdVisualAssetsDir(), "composed_preview_tmp", "job_old")
	_ = os.MkdirAll(expiredTmpPreview, 0o755)
	_ = os.WriteFile(filepath.Join(expiredTmpPreview, "x.png"), []byte("tmp"), 0o644)
	_ = os.Chtimes(filepath.Join(expiredTmpPreview, "x.png"), expiredAt, expiredAt)
	_ = os.Chtimes(expiredTmpPreview, expiredAt, expiredAt)

	srv.CleanupExpiredJdDerivedDirs()
	if _, err := os.Stat(rawClean); err != nil {
		t.Fatalf("video raw_clean.mp4 must NEVER be deleted by CleanupExpiredJdDerivedDirs: %v", err)
	}
	if _, err := os.Stat(vidRecipe); err != nil {
		t.Fatalf("video video_recipe.json must NEVER be deleted by CleanupExpiredJdDerivedDirs: %v", err)
	}
	if _, err := os.Stat(staleTmpFile); !os.IsNotExist(err) {
		t.Fatalf("expected non-protected expired tmp file inside video composed/ to be removed")
	}
	if _, err := os.Stat(expiredTmpPreview); !os.IsNotExist(err) {
		t.Fatalf("expected expired composed_preview_tmp dir to be removed")
	}
}
