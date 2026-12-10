package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/server"
	"meituan-novel-backend/internal/store"
)

func sanitizeSandboxProxyEnv() {
	for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
		v := strings.ToLower(strings.TrimSpace(os.Getenv(k)))
		if strings.Contains(v, "127.0.0.1:57777") || strings.Contains(v, "localhost:57777") {
			_ = os.Unsetenv(k)
		}
	}
}

func isTransientPipelineErr(err error) bool {
	if err == nil {
		return false
	}
	low := strings.ToLower(err.Error())
	return strings.Contains(low, "429") ||
		strings.Contains(low, "rate limit") ||
		strings.Contains(low, "timeout") ||
		strings.Contains(low, "deadline") ||
		strings.Contains(low, "502") ||
		strings.Contains(low, "503") ||
		strings.Contains(low, "504") ||
		strings.Contains(low, "eof") ||
		strings.Contains(low, "connection reset")
}

func isAccessoryOrFootwearSku(it model.JdSkuPoolItem) bool {
	joined := strings.ToLower(strings.TrimSpace(it.CatL3 + " " + it.CatL2 + " " + it.SkuName + " " + it.CollectedTitle))
	for _, kw := range []string{
		"户外配饰", "配饰", "帽", "冷帽", "针织帽", "渔夫帽", "棒球帽", "雷锋帽", "头巾", "面罩", "护耳",
		"手套", "护腕", "冰袖", "袖套", "袜", "鞋", "跑鞋", "跑步鞋", "板鞋", "休闲鞋", "运动鞋", "徒步鞋",
	} {
		if strings.Contains(joined, kw) {
			return true
		}
	}
	return false
}

func shouldExitAfterPrep(
	importAssetsDir string,
	purgeAssets, purgeContents, purgeNonGrid bool,
	runAiFilter, refilterAccessories, ensureMultiview, skipPosts bool,
	skuPoolID int64,
	fillAllSlots bool,
	visitedFlags map[string]bool,
) bool {
	if !(strings.TrimSpace(importAssetsDir) != "" || purgeAssets || purgeContents || purgeNonGrid) {
		return false
	}
	if runAiFilter || refilterAccessories || ensureMultiview || skipPosts || skuPoolID != 0 {
		return false
	}
	for _, name := range []string{"per-category-limit", "category-level", "cat-l3", "slot"} {
		if visitedFlags[name] {
			return false
		}
	}
	if visitedFlags["fill-all-slots"] && fillAllSlots {
		return false
	}
	return true
}

func main() {
	sanitizeSandboxProxyEnv()

	skuPoolID := flag.Int64("id", 0, "单条验证模式：指定 jd_sku_pool.id")
	previewID := flag.Int64("preview-id", 0, "仅打印指定 SKU ID 的 preview-prompt 编排结果 JSON，不消耗生图")
	categoryLevel := flag.String("category-level", "cat_l3", "批量类目维度：cat_l2 | cat_l3 | all")
	catL3Filter := flag.String("cat-l3", "", "仅处理指定三级类目的 SKU（如 冲锋衣裤）")
	perLimit := flag.Int("per-category-limit", 0, "批量模式下每个类目挑选的 SKU 数量（0 表示不限）")
	onlyMultiviewReady := flag.Bool("only-multiview-ready", true, "成片阶段仅挑选 16:9 多视图已就绪的 SKU")
	autoBuildMultiview := flag.Bool("auto-build-multiview", false, "当多视图未就绪时是否自动补全 16:9 多视图")
	mode := flag.String("mode", "grid", "成片生成模式：grid（默认，4K 2×2 四宫格净切） | single（4 镜头并发单图直出）")
	envMode := flag.String("env-mode", "multi_angle", "空镜模式：multi_angle（默认，同景多视角 V1/V2/V3 轮换） | single（单张固定空镜）")
	imageModel := flag.String("image-model", "gemini-nano-banana-2.1-4k", "绘图模型：gemini-nano-banana-2.1-4k | gemini-nano-banana-2.1-2k | gpt-image-2 | gpt-image-2.6-sunburst | auto")
	vlmModel := flag.String("vlm-model", "glm-5.3-flash", "多模态分析/筛图模型")
	strictSelfHost := flag.Bool("strict-selfhost", false, "若自建 MiniMax-H3 离线则直接报错，绝不穿透到商业网关计费")
	slotIndex := flag.Int("slot", 0, "方向槽位：0(自动顺选1..5) | 1..5")
	concurrency := flag.Int("concurrency", 50, "并发工作协程数")
	imageConcurrency := flag.Int("image-concurrency", 50, "全局单镜头生图并发门控上限")
	dryRun := flag.Bool("dry-run", false, "仅打印规划清单，不执行任何生图与文案调用")
	actor := flag.String("actor", "批产调度", "操作人名称")

	serveDistillBridge := flag.String("serve-distill-bridge", "", "若非空（如 127.0.0.1:16008），启动本地资产提炼网关桥接")
	importAssetsDir := flag.String("import-assets-dir", "", "若非空，从该目录读取系统视觉资产包并入库 jd_visual_assets")
	pruneMissingEnvs := flag.Bool("prune-missing-envs", false, "与 -import-assets-dir 联用，清理数据库中已从 场景索引.json 移除的 env_sheet 及对应孤儿火山 TOS / 本地缓存对象")
	pruneMissingPoses := flag.Bool("prune-missing-poses", false, "与 -import-assets-dir 联用，清理数据库中已从 动作索引.json 移除的 pose_single 及对应孤儿火山 TOS / 本地缓存对象")
	purgeAssets := flag.Bool("purge-assets", false, "导入前清空旧版 jd_visual_assets 记录与磁盘托管文件")
	purgeContents := flag.Bool("purge-contents", false, "先在线备份数据库，再清空旧版 jd_contents 图文记录与本地成片目录")
	purgeNonGrid := flag.Bool("purge-non-grid", false, "先备份数据库，再清理非四宫格（mode!=grid）旧版图文并清理 _staging")
	forceRegenerate := flag.Bool("force-regenerate", false, "强制忽略 _staging 缓存重新生图")
	fillAllSlots := flag.Bool("fill-all-slots", true, "扫描并补齐匹配 SKU 的所有缺失与驳回槽位（同 SKU 内严格串行）")
	runAiFilter := flag.Bool("run-ai-filter", false, "全池/配额 SKU 并发执行 AI 智能筛图分析")
	forceReFilter := flag.Bool("force-refilter", false, "与 -run-ai-filter 联用，强制重跑 AI 筛图（含已有 rule/ai 记录）")
	refilterAccessories := flag.Bool("refilter-accessories", false, "批量重筛小件配饰/鞋帽手套 SKU 的异色图")
	ensureMultiview := flag.Bool("ensure-multiview", false, "并发补全/刷新 16:9 无字多视图")
	skipPosts := flag.Bool("skip-posts", false, "仅执行前面准备阶段，跳过 3:4 成片与文案步骤")
	flag.Parse()

	runMode := strings.ToLower(strings.TrimSpace(*mode))
	if runMode != "grid" {
		runMode = "single"
	}

	cfg := store.RuntimeConfig("", "")
	st, err := store.NewWithConfig(cfg)
	if err != nil {
		log.Fatalf("打开数据库失败: %v", err)
	}
	defer st.Close()

	srv := server.New(st, "cli-post-runner", "")
	srv.EnsureBuiltinCenterSkills()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// 模式 1：启动本地资产提炼网关桥（给 distiller_tool.py 复用贝壳已配置的 gpt-image-2 4K 与 glm-5.3-flash）
	if strings.TrimSpace(*serveDistillBridge) != "" {
		if bErr := srv.ServeLocalDistillGatewayBridge(ctx, strings.TrimSpace(*serveDistillBridge), *imageModel, *vlmModel); bErr != nil {
			log.Fatalf("启动提炼网关桥失败: %v", bErr)
		}
		return
	}

	// 可选清理：清空旧版 jd_contents（自动先在线备份 DB）
	if *purgeContents {
		if *dryRun {
			fmt.Println("▶ [DRY-RUN] 将在线备份数据库并清空旧版 jd_contents (graphic) 记录")
		} else {
			bakPath, delCnt, pErr := st.BackupAndPurgeJdGraphicContents()
			if pErr != nil {
				log.Fatalf("❌ 在线备份并清空旧 jd_contents 失败: %v", pErr)
			}
			fmt.Printf("🧹 已完成 DB 在线备份与旧稿清理: backup=%s | 删除 jd_contents=%d\n", bakPath, delCnt)
		}
	}

	// 可选清理：仅清理非四宫格（mode != grid）旧图文记录并保留已有 4K 四宫格成片
	plannedDeleteSet := make(map[int64]bool)
	if *purgeNonGrid {
		allGraphic, lErr := st.ListJdContents("graphic", "", "", "", "", 10000)
		if lErr != nil {
			log.Fatalf("❌ 读取现有图文列表失败: %v", lErr)
		}
		var nonGridIDs []int64
		var keepGridIDs []int64
		for _, it := range allGraphic {
			recipePath := filepath.Join(st.DataDir(), "jd", fmt.Sprintf("%d", it.ID), "recipe_meta.json")
			isGrid := false
			if raw, rErr := os.ReadFile(recipePath); rErr == nil {
				var meta struct {
					Mode string `json:"mode"`
				}
				if json.Unmarshal(raw, &meta) == nil && strings.EqualFold(strings.TrimSpace(meta.Mode), "grid") {
					isGrid = true
				}
			}
			if isGrid {
				keepGridIDs = append(keepGridIDs, it.ID)
			} else {
				nonGridIDs = append(nonGridIDs, it.ID)
			}
		}
		if *dryRun {
			for _, id := range nonGridIDs {
				plannedDeleteSet[id] = true
			}
			fmt.Printf("▶ [DRY-RUN] -purge-non-grid 盘点：保留 grid=%v (%d条)，将清理 non-grid=%v (%d条)\n",
				keepGridIDs, len(keepGridIDs), nonGridIDs, len(nonGridIDs))
		} else {
			if cfg.DBPath != "" {
				bakDir := filepath.Join(filepath.Dir(cfg.DBPath), "backups")
				if mkErr := os.MkdirAll(bakDir, 0o755); mkErr != nil {
					log.Fatalf("❌ 创建数据库备份目录失败: %v", mkErr)
				}
				bakPath := filepath.Join(bakDir, "novel.db.pre_grid4k_regen.bak")
				if srcF, sErr := os.Open(cfg.DBPath); sErr == nil {
					if dstF, dErr := os.Create(bakPath); dErr == nil {
						_, _ = io.Copy(dstF, srcF)
						_ = dstF.Close()
					}
					_ = srcF.Close()
					fmt.Printf("💾 已创建数据库备份: %s\n", bakPath)
				}
			}
			if len(nonGridIDs) > 0 {
				delCnt, dErr := st.DeleteJdContents(nonGridIDs, "graphic")
				if dErr != nil {
					log.Fatalf("❌ 删除非四宫格旧稿件失败: %v", dErr)
				}
				fmt.Printf("🧹 已清理非四宫格旧稿件: 删除=%d (%v) | 保留 grid=%v (%d条)\n",
					delCnt, nonGridIDs, keepGridIDs, len(keepGridIDs))
			} else {
				fmt.Printf("✔ 无需清理非四宫格稿件 | 保留 grid=%v (%d条)\n", keepGridIDs, len(keepGridIDs))
			}
			stagingRoot := filepath.Join(st.DataDir(), "jd", "_staging")
			_ = os.RemoveAll(stagingRoot)
			fmt.Printf("🧹 已重置缓存目录: %s\n", stagingRoot)
		}
	}

	// 可选清理：导入前清空旧版视觉资产
	if *purgeAssets {
		if *dryRun {
			fmt.Println("▶ [DRY-RUN] 将清空旧版 jd_visual_assets 记录与磁盘文件")
		} else {
			purgedCnt, pErr := st.PurgeAllJdVisualAssets()
			if pErr != nil {
				log.Fatalf("❌ 清空旧版视觉资产失败: %v", pErr)
			}
			fmt.Printf("🧹 已清空旧版视觉资产: 删除记录=%d\n", purgedCnt)
		}
	}

	// 模式 2：导入实拍视觉资产库入库 jd_visual_assets + 刷新 index_snapshot.json
	if dir := strings.TrimSpace(*importAssetsDir); dir != "" {
		if *dryRun {
			fmt.Printf("▶ [DRY-RUN] 将从目录导入系统视觉资产至 jd_visual_assets: %s\n", dir)
			if *pruneMissingPoses {
				fmt.Printf("▶ [DRY-RUN] 将对比目录 %s 清理失效动作记录与云端 TOS / 本地缓存对象\n", dir)
			}
			if *pruneMissingEnvs {
				fmt.Printf("▶ [DRY-RUN] 将对比目录 %s 清理失效空镜记录与云端 TOS / 本地缓存对象\n", dir)
			}
		} else {
			started := time.Now()
			imp, upd, skip, stats, iErr := srv.ImportJdVisualAssetsFromLocalDir(dir, "v3.0-assets-pack")
			if iErr != nil {
				log.Fatalf("❌ 导入系统视觉资产失败: %v", iErr)
			}
			fmt.Printf("✅ 视觉资产入库完成: 新增=%d 更新=%d 跳过=%d | 库总计=%d (线稿=%d 空镜=%d 卡牌=%d) | 快照=%s | 耗时=%s\n",
				imp, upd, skip, stats.Total, stats.PoseCount, stats.EnvCount, stats.CardCount,
				st.JdVisualAssetsSnapshotPath(), time.Since(started).Round(time.Millisecond))
			if *pruneMissingPoses {
				pStart := time.Now()
				delDB, delCloud, delLocal, pErr := srv.PruneMissingJdPoseAssetsFromPackDir(ctx, dir)
				if pErr != nil {
					log.Fatalf("❌ 清理失效动作记录与云端对象失败: %v", pErr)
				}
				fmt.Printf("🧹 已清理失效动作: DB删除=%d | 云端TOS删除=%d | 本地缓存删除=%d | 耗时=%s\n",
					delDB, delCloud, delLocal, time.Since(pStart).Round(time.Millisecond))
			}
			if *pruneMissingEnvs {
				pStart := time.Now()
				delDB, delCloud, delLocal, pErr := srv.PruneMissingJdEnvAssetsFromPackDir(ctx, dir)
				if pErr != nil {
					log.Fatalf("❌ 清理失效空镜记录与云端对象失败: %v", pErr)
				}
				fmt.Printf("🧹 已清理失效空镜: DB删除=%d | 云端TOS删除=%d | 本地缓存删除=%d | 耗时=%s\n",
					delDB, delCloud, delLocal, time.Since(pStart).Round(time.Millisecond))
			}
		}
	}

	if *previewID > 0 {
		sku, sErr := st.GetJdSkuPoolItem(*previewID)
		if sErr != nil || sku == nil {
			log.Fatalf("未找到 SKU ID=%d: %v", *previewID, sErr)
		}
		payload := srv.BuildJdSkuPostPreviewPayload(ctx, *sku, server.JdAutoGeneratePostReq{
			SlotIndex: *slotIndex,
			Mode:      runMode,
		})
		outBytes, _ := json.MarshalIndent(payload, "", "  ")
		fmt.Println(string(outBytes))
		return
	}

	if *skipPosts && !*runAiFilter && !*refilterAccessories && !*ensureMultiview {
		return
	}
	visitedFlags := make(map[string]bool)
	flag.Visit(func(f *flag.Flag) {
		visitedFlags[f.Name] = true
	})
	if shouldExitAfterPrep(
		*importAssetsDir,
		*purgeAssets, *purgeContents, *purgeNonGrid,
		*runAiFilter, *refilterAccessories, *ensureMultiview, *skipPosts,
		*skuPoolID, *fillAllSlots, visitedFlags,
	) {
		return
	}

	// 准备阶段 A & B：AI 筛图 / 小件配饰重筛 & 16:9 多视图补齐
	if *runAiFilter || *refilterAccessories || *ensureMultiview {
		allCollected, err := st.ListJdSkuPoolFiltered(0, "", "", "", "", "", "", "", "", "", "collected", "", 0)
		if err != nil {
			log.Fatalf("读取已采集 SKU 列表失败: %v", err)
		}
		sort.SliceStable(allCollected, func(i, j int) bool {
			return allCollected[i].ID < allCollected[j].ID
		})

		if *runAiFilter || *refilterAccessories {
			filterTargets := make([]model.JdSkuPoolItem, 0, len(allCollected))
			for _, it := range allCollected {
				if *refilterAccessories && !*runAiFilter {
					if isAccessoryOrFootwearSku(it) {
						filterTargets = append(filterTargets, it)
					}
					continue
				}
				stStr := ""
				if it.ImageFilter != nil {
					stStr = strings.ToLower(strings.TrimSpace(it.ImageFilter.Status))
				}
				forceThis := *forceReFilter || (*refilterAccessories && isAccessoryOrFootwearSku(it))
				if !forceThis && (stStr == "ai_filtered" || stStr == "manual_verified" || stStr == "manual_salvage") {
					continue
				}
				filterTargets = append(filterTargets, it)
			}
			stageName := "AI筛图"
			if *refilterAccessories && !*runAiFilter {
				stageName = "小件配饰重筛"
			}
			fmt.Printf("▶ [阶段 A] 启动 %s：待处理=%d / 总计=%d（并发=%d, 模型=%s）\n",
				stageName, len(filterTargets), len(allCollected), *concurrency, *vlmModel)
			if len(filterTargets) > 0 && !*dryRun {
				runConcurrentSkuStage(ctx, filterTargets, *concurrency, stageName, func(it model.JdSkuPoolItem) (string, error) {
					itemCopy := it
					f, _, kept, rej, _, fErr := srv.FilterOneJdSkuWithAI(ctx, &itemCopy, *vlmModel, *actor, "127.0.0.1")
					if fErr != nil {
						return "", fErr
					}
					return fmt.Sprintf("kept=%d rej=%d model=%s", kept, rej, f.Model), nil
				})
			}
			// 重新拉取更新后的参考图与 multiview 变更标记
			allCollected, err = st.ListJdSkuPoolFiltered(0, "", "", "", "", "", "", "", "", "", "collected", "", 0)
			if err != nil {
				log.Fatalf("刷新 SKU 列表失败: %v", err)
			}
			sort.SliceStable(allCollected, func(i, j int) bool {
				return allCollected[i].ID < allCollected[j].ID
			})
		}

		if *ensureMultiview {
			mvTargets := make([]model.JdSkuPoolItem, 0, len(allCollected))
			for _, it := range allCollected {
				needRefresh := !server.IsJdSkuMultiviewReady(it) ||
					(it.Multiview != nil && strings.Contains(it.Multiview.Summary, "建议重新生成"))
				if needRefresh {
					mvTargets = append(mvTargets, it)
				}
			}
			fmt.Printf("▶ [阶段 B] 启动 16:9 无字多视图生成/重刷：待处理=%d / 总计=%d（并发=%d, 模型=%s）\n",
				len(mvTargets), len(allCollected), *concurrency, *imageModel)
			if len(mvTargets) > 0 && !*dryRun {
				runConcurrentSkuStage(ctx, mvTargets, *concurrency, "16:9多视图", func(it model.JdSkuPoolItem) (string, error) {
					reqMV := server.JdMultiviewCLIReq("none")
					if it.Multiview != nil && strings.Contains(it.Multiview.Summary, "建议重新生成") {
						reqMV = server.ForceRefreshJdMultiviewReq("none")
					}
					mv, mvErr := srv.GenerateOneJdSkuMultiview(ctx, it, reqMV, *actor, "127.0.0.1")
					if mvErr != nil {
						return "", mvErr
					}
					return fmt.Sprintf("hasBack=%v model=%s", mv.HasBack, mv.Model), nil
				})
			}
		}

		if *skipPosts {
			return
		}
	}

	var imageSem chan struct{}
	if *imageConcurrency > 0 {
		imageSem = make(chan struct{}, *imageConcurrency)
	}

	req := server.JdAutoGeneratePostReq{
		SlotIndex:          *slotIndex,
		AutoBuildMultiview: *autoBuildMultiview,
		Mode:               runMode,
		EnvMode:            strings.TrimSpace(*envMode),
		ImageModel:         *imageModel,
		StrictSelfHost:     *strictSelfHost,
		ForceRegenerate:    *forceRegenerate,
		ImageSem:           imageSem,
	}

	if *skuPoolID > 0 {
		sku, sErr := st.GetJdSkuPoolItem(*skuPoolID)
		if sErr != nil || sku == nil {
			log.Fatalf("未找到 SKU ID=%d: %v", *skuPoolID, sErr)
		}
		if *slotIndex > 0 || !*fillAllSlots {
			if *dryRun {
				fmt.Printf("DRY-RUN 单条命中: id=%d sku=%s catL3=%s title=%s\n", sku.ID, sku.SkuID, sku.CatL3, sku.SkuName)
				return
			}
			started := time.Now()
			res, status, gErr := srv.GenerateOneJdSkuPost(ctx, *sku, req, 2, 0, "", *actor, "127.0.0.1", false)
			if gErr != nil {
				log.Fatalf("❌ 单条生图成篇失败 (id=%d, status=%d, 耗时=%s): %v", sku.ID, status, time.Since(started).Round(time.Millisecond), gErr)
			}
			if skipped, _ := res["skipped"].(bool); skipped {
				fmt.Printf("⏭️ 单条智能跳过 (未计费生图): id=%d sku=%s reason=%v multimodal=%v model=%v 耗时=%s\n",
					sku.ID, sku.SkuID, res["skipReason"], res["multimodalUsed"], res["promptGenModel"], time.Since(started).Round(time.Millisecond))
				return
			}
			fmt.Printf("✅ 单条成篇成功: id=%d sku=%s mode=%v bodyZone=%v route=%v orch=%v multimodal=%v model=%v primaryHex=%v 耗时=%s\n",
				sku.ID, sku.SkuID, res["mode"], res["bodyZone"], res["assetRouteMode"], res["usedOrchestrator"], res["multimodalUsed"], res["imageModel"], res["primaryHex"], time.Since(started).Round(time.Millisecond))
			return
		}
		detail, _ := st.GetJdSkuPoolWithItems(0, sku.ID, "")
		maxSlot := store.ClampJdMaxCount(sku.MaxCount)
		used := make(map[int]bool)
		if detail != nil && detail.Item != nil {
			for _, post := range detail.Item.Items {
				if plannedDeleteSet[post.ID] || strings.EqualFold(strings.TrimSpace(post.AuditStatus), "rejected") {
					continue
				}
				if post.SlotIndex >= 1 && post.SlotIndex <= 5 {
					used[post.SlotIndex] = true
				}
			}
		}
		var missing []int
		for sIdx := 1; sIdx <= maxSlot; sIdx++ {
			if !used[sIdx] {
				missing = append(missing, sIdx)
			}
		}
		if len(missing) == 0 {
			fmt.Printf("✔ 单条 SKU (id=%d sku=%s) 全部 %d 个槽位均已满额\n", sku.ID, sku.SkuID, maxSlot)
			return
		}
		if *dryRun {
			fmt.Printf("DRY-RUN 单条全槽位补齐: id=%d sku=%s max=%d missingSlots=%v %s\n", sku.ID, sku.SkuID, maxSlot, missing, sku.SkuName)
			return
		}
		for _, sIdx := range missing {
			slotReq := req
			slotReq.SlotIndex = sIdx
			started := time.Now()
			res, status, gErr := srv.GenerateOneJdSkuPost(ctx, *sku, slotReq, 2, 0, "", *actor, "127.0.0.1", false)
			if gErr != nil {
				log.Fatalf("❌ 单条槽位补齐失败 (id=%d slot=%d, status=%d, 耗时=%s): %v", sku.ID, sIdx, status, time.Since(started).Round(time.Millisecond), gErr)
			}
			if skipped, _ := res["skipped"].(bool); skipped {
				fmt.Printf("⏭️ [id=%d slot=%d] SKIPPED: %v\n", sku.ID, sIdx, res["skipReason"])
			} else {
				fmt.Printf("✅ [id=%d slot=%d] 成篇成功 mode=%v model=%v 耗时=%s\n", sku.ID, sIdx, res["mode"], res["imageModel"], time.Since(started).Round(time.Millisecond))
			}
		}
		return
	}

	if *fillAllSlots {
		list, err := st.ListJdSkuPoolFiltered(0, "", "", "", "", "", "", "", "", "", "collected", "", 0)
		if err != nil {
			log.Fatalf("读取已采集 SKU 列表失败: %v", err)
		}
		sort.SliceStable(list, func(i, j int) bool {
			return list[i].ID < list[j].ID
		})

		type skuFillTask struct {
			Sku          model.JdSkuPoolItem
			MissingSlots []int
		}
		catMatched := make(map[string]int)
		var fillTasks []skuFillTask
		totalMissingSlots := 0
		wantCat := strings.TrimSpace(*catL3Filter)

		for _, it := range list {
			if wantCat != "" && !strings.EqualFold(strings.TrimSpace(it.CatL3), wantCat) {
				continue
			}
			if *onlyMultiviewReady && !server.IsJdSkuMultiviewReady(it) {
				continue
			}
			if *perLimit > 0 && catMatched[it.CatL3] >= *perLimit {
				continue
			}
			detail, dErr := st.GetJdSkuPoolWithItems(0, it.ID, "")
			if dErr != nil || detail == nil || detail.Item == nil {
				continue
			}
			maxSlot := store.ClampJdMaxCount(it.MaxCount)
			used := make(map[int]bool, len(detail.Item.Items))
			for _, post := range detail.Item.Items {
				if plannedDeleteSet[post.ID] || strings.EqualFold(strings.TrimSpace(post.AuditStatus), "rejected") {
					continue
				}
				if post.SlotIndex >= 1 && post.SlotIndex <= 5 {
					used[post.SlotIndex] = true
				}
			}
			var missing []int
			for sIdx := 1; sIdx <= maxSlot; sIdx++ {
				if *slotIndex > 0 && sIdx != *slotIndex {
					continue
				}
				if !used[sIdx] {
					missing = append(missing, sIdx)
				}
			}
			catMatched[it.CatL3]++
			if len(missing) > 0 {
				fillTasks = append(fillTasks, skuFillTask{
					Sku:          *detail.Item,
					MissingSlots: missing,
				})
				totalMissingSlots += len(missing)
			}
		}

		if len(fillTasks) == 0 {
			fmt.Println("✔ 所有符合条件的 SKU 槽位均已满额，无需补齐")
			return
		}
		fmt.Printf("▶ [-fill-all-slots] 规划命中 %d 个 SKU（累计待产 %d 个槽位，mode=%s，imageModel=%s，concurrency=%d）\n",
			len(fillTasks), totalMissingSlots, runMode, *imageModel, *concurrency)
		for _, ft := range fillTasks {
			fmt.Printf("   - [%s] id=%d sku=%s max=%d missingSlots=%v %s\n",
				ft.Sku.CatL3, ft.Sku.ID, ft.Sku.SkuID, store.ClampJdMaxCount(ft.Sku.MaxCount), ft.MissingSlots, ft.Sku.SkuName)
		}
		if *dryRun {
			fmt.Printf("✔ DRY-RUN 校验通过：共命中 %d 个 SKU、%d 个待生成槽位（零生图计费）。\n", len(fillTasks), totalMissingSlots)
			return
		}

		workers := *concurrency
		if workers < 1 {
			workers = 1
		}
		if workers > len(fillTasks) {
			workers = len(fillTasks)
		}
		var cursor atomic.Int64
		var okSlots, skipSlots, failSlots atomic.Int64
		var failMu sync.Mutex
		var failList []string
		var wg sync.WaitGroup
		startedAll := time.Now()

		for w := 0; w < workers; w++ {
			workerIdx := w
			wg.Add(1)
			go func() {
				defer wg.Done()
				// 错峰启动，确保前序 worker 完成 Stage-1 写入 skuInFlightSlotRecipes 后下一个 worker 再选景，消除并发撞景
				if workerIdx > 0 {
					select {
					case <-ctx.Done():
						return
					case <-time.After(time.Duration(workerIdx) * 3500 * time.Millisecond):
					}
				}
				for {
					if ctx.Err() != nil {
						return
					}
					idx := int(cursor.Add(1) - 1)
					if idx >= len(fillTasks) {
						return
					}
					ft := fillTasks[idx]
					for _, sIdx := range ft.MissingSlots {
						if ctx.Err() != nil {
							return
						}
						slotReq := req
						slotReq.SlotIndex = sIdx
						var res map[string]any
						var gErr error
						slotStarted := time.Now()
						for attempt := 0; attempt < 3; attempt++ {
							if attempt > 0 {
								select {
								case <-ctx.Done():
									return
								case <-time.After(3 * time.Second):
								}
							}
							res, _, gErr = srv.GenerateOneJdSkuPost(ctx, ft.Sku, slotReq, 2, 0, "", *actor, "127.0.0.1", false)
							if gErr == nil {
								break
							}
							if errors.Is(gErr, context.Canceled) || errors.Is(gErr, context.DeadlineExceeded) {
								break
							}
						}
						if gErr != nil {
							failSlots.Add(1)
							failMu.Lock()
							failList = append(failList, fmt.Sprintf("id=%d slot=%d sku=%s err=%v", ft.Sku.ID, sIdx, ft.Sku.SkuID, gErr))
							failMu.Unlock()
							fmt.Printf("   ❌ [id=%d slot=%d] 失败 (%s): %v\n", ft.Sku.ID, sIdx, time.Since(slotStarted).Round(time.Millisecond), gErr)
							continue
						}
						if skipped, _ := res["skipped"].(bool); skipped {
							skipSlots.Add(1)
							fmt.Printf("   ⏭️ [id=%d slot=%d] SKIPPED: %v\n", ft.Sku.ID, sIdx, res["skipReason"])
						} else {
							okSlots.Add(1)
							fmt.Printf("   ✔ [id=%d slot=%d] mode=%v model=%v route=%v 耗时=%s\n",
								ft.Sku.ID, sIdx, res["mode"], res["imageModel"], res["assetRouteMode"], time.Since(slotStarted).Round(time.Millisecond))
						}
					}
				}
			}()
		}
		wg.Wait()
		fmt.Printf("✅ [-fill-all-slots] 批产结束：计划槽位=%d 成功=%d 跳过=%d 失败=%d 总耗时=%s\n",
			totalMissingSlots, okSlots.Load(), skipSlots.Load(), failSlots.Load(), time.Since(startedAll).Round(time.Second))
		for _, f := range failList {
			fmt.Println("   失败明细:", f)
		}
		if failSlots.Load() > 0 && okSlots.Load() == 0 {
			os.Exit(1)
		}
		return
	}

	targets, err := srv.PlanJdPostSKUs(*categoryLevel, *perLimit, *onlyMultiviewReady)
	if err != nil {
		log.Fatalf("规划批量种草图文清单失败: %v", err)
	}
	if wantCat := strings.TrimSpace(*catL3Filter); wantCat != "" {
		filtered := make([]model.JdSkuPoolItem, 0, len(targets))
		for _, t := range targets {
			if strings.EqualFold(strings.TrimSpace(t.CatL3), wantCat) {
				filtered = append(filtered, t)
			}
		}
		targets = filtered
	}
	if len(targets) == 0 {
		fmt.Println("✔ 当前筛选范围内没有符合条件的待制作 SKU")
		return
	}

	catCount := make(map[string]int)
	for _, t := range targets {
		catCount[t.CatL3]++
	}
	fmt.Printf("▶ 规划命中 %d 条 SKU（覆盖 %d 个三级类目，mode=%s，imageConcurrency=%d，onlyMultiviewReady=%v，imageModel=%s，strictSelfHost=%v）\n",
		len(targets), len(catCount), runMode, *imageConcurrency, *onlyMultiviewReady, *imageModel, *strictSelfHost)
	for _, t := range targets {
		fmt.Printf("   - [%s] id=%d sku=%s mv=%s %s\n", t.CatL3, t.ID, t.SkuID, func() string {
			if t.Multiview != nil {
				return t.Multiview.Status
			}
			return "none"
		}(), t.SkuName)
	}
	if *dryRun {
		fmt.Printf("✔ DRY-RUN 校验通过：共命中 %d 个三级类目，合计 %d 条待产 SKU（零生图计费）。\n", len(catCount), len(targets))
		return
	}

	okCnt, failCnt := runConcurrentSkuStage(ctx, targets, *concurrency, "3:4种草成篇", func(sku model.JdSkuPoolItem) (string, error) {
		res, _, gErr := srv.GenerateOneJdSkuPost(ctx, sku, req, 2, 0, "", *actor, "127.0.0.1", false)
		if gErr != nil {
			return "", gErr
		}
		if skipped, _ := res["skipped"].(bool); skipped {
			return fmt.Sprintf("SKIPPED: %v", res["skipReason"]), nil
		}
		return fmt.Sprintf("route=%v orch=%v vlm=%v model=%v hex=%v",
			res["assetRouteMode"], res["usedOrchestrator"], res["multimodalUsed"], res["imageModel"], res["primaryHex"]), nil
	})
	if failCnt > 0 && okCnt == 0 {
		os.Exit(1)
	}
}

func runConcurrentSkuStage(
	ctx context.Context,
	targets []model.JdSkuPoolItem,
	concurrency int,
	stageLabel string,
	fn func(model.JdSkuPoolItem) (string, error),
) (int64, int64) {
	workers := concurrency
	if workers < 1 {
		workers = 1
	}
	if workers > len(targets) {
		workers = len(targets)
	}

	started := time.Now()
	var cursor atomic.Int64
	var doneCount atomic.Int64
	var okCount atomic.Int64
	var skipCount atomic.Int64
	var failCount atomic.Int64
	var wg sync.WaitGroup
	var failMu sync.Mutex
	var failures []string

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				if ctx.Err() != nil {
					return
				}
				idx := int(cursor.Add(1) - 1)
				if idx >= len(targets) {
					return
				}
				sku := targets[idx]
				var detail string
				var gErr error
				for attempt := 0; attempt <= 1; attempt++ {
					detail, gErr = fn(sku)
					if gErr == nil || !isTransientPipelineErr(gErr) || attempt == 1 {
						break
					}
					select {
					case <-ctx.Done():
						return
					case <-time.After(3 * time.Second):
					}
				}
				if gErr != nil {
					failCount.Add(1)
					failMu.Lock()
					failures = append(failures, fmt.Sprintf("id=%d sku=%s cat=%s err=%s", sku.ID, sku.SkuID, sku.CatL3, gErr.Error()))
					failMu.Unlock()
				} else if strings.HasPrefix(detail, "SKIPPED:") {
					skipCount.Add(1)
					fmt.Printf("   ⏭️ [%s id=%d %s] %s\n", stageLabel, sku.ID, sku.CatL3, detail)
				} else {
					okCount.Add(1)
					fmt.Printf("   ✔ [%s id=%d %s] %s\n", stageLabel, sku.ID, sku.CatL3, detail)
				}
				cur := doneCount.Add(1)
				if cur%5 == 0 || int(cur) == len(targets) {
					fmt.Printf("⏳ [%s] 进度：%d / %d（成功 %d · 跳过 %d · 失败 %d · 已耗时 %s）\n",
						stageLabel, cur, len(targets), okCount.Load(), skipCount.Load(), failCount.Load(), time.Since(started).Round(time.Second))
				}
			}
		}()
	}
	wg.Wait()

	fmt.Printf("✅ [%s] 完成：计划=%d 成功=%d 跳过=%d 失败=%d 总耗时=%s\n",
		stageLabel, len(targets), okCount.Load(), skipCount.Load(), failCount.Load(), time.Since(started).Round(time.Second))
	for _, f := range failures {
		fmt.Println("   失败明细:", f)
	}
	return okCount.Load(), failCount.Load()
}
