package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"meituan-novel-backend/internal/server"
	"meituan-novel-backend/internal/store"
)

func main() {
	skuPoolID := flag.Int64("id", 0, "单条验证模式：指定 jd_sku_pool.id")
	categoryLevel := flag.String("category-level", "cat_l3", "批量模式类目维度：cat_l2 | cat_l3 | all")
	perLimit := flag.Int("per-category-limit", 10, "批量模式每类目限额")
	onlyFiltered := flag.Bool("only-filtered", true, "仅挑选已完成 AI 筛图或人工核验的商品")
	concurrency := flag.Int("concurrency", 12, "批量模式并发度")
	labelMode := flag.String("label-mode", "none", "标签模式：none | zh")
	actor := flag.String("actor", "运维调度", "操作人名称")
	flag.Parse()

	cfg := store.RuntimeConfig("", "")
	st, err := store.NewWithConfig(cfg)
	if err != nil {
		log.Fatalf("打开数据库失败: %v", err)
	}
	defer st.Close()

	srv := server.New(st, "cli-runner", "")
	srv.EnsureBuiltinCenterSkills()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if *skuPoolID > 0 {
		sku, err := st.GetJdSkuPoolItem(*skuPoolID)
		if err != nil || sku == nil {
			log.Fatalf("未找到 SKU ID=%d: %v", *skuPoolID, err)
		}
		reused := sku.Multiview != nil && sku.Multiview.Status != "ready" && strings.TrimSpace(sku.Multiview.Prompt) != ""
		started := time.Now()
		mv, err := srv.GenerateOneJdSkuMultiview(ctx, *sku, server.JdMultiviewCLIReq(*labelMode), *actor, "127.0.0.1")
		if err != nil {
			log.Fatalf("❌ 单条生成失败 (id=%d, sku=%s, 耗时=%s): %v", sku.ID, sku.SkuID, time.Since(started).Round(time.Millisecond), err)
		}
		fmt.Printf("✅ 单条生成成功: id=%d sku=%s model=%s promptModel=%s reusedPrompt=%v url=%s 耗时=%s\n",
			sku.ID, sku.SkuID, mv.Model, mv.PromptModel, reused, mv.URL, time.Since(started).Round(time.Millisecond))
		return
	}

	targets, plan, err := srv.PlanJdMultiviewSKUs(*categoryLevel, *perLimit, *onlyFiltered)
	if err != nil {
		log.Fatalf("规划批量多视图清单失败: %v", err)
	}
	if len(targets) == 0 {
		fmt.Printf("✔ 当前筛选范围内已无待生成多视图的 SKU（总就绪=%d, 已完成=%d）\n", plan.TotalReady, plan.AlreadyMultiview)
		return
	}
	workers := *concurrency
	if workers < 1 {
		workers = 1
	}
	if workers > len(targets) {
		workers = len(targets)
	}

	fmt.Printf("▶ 启动批量 16:9 多视图生成：类目数=%d 待处理=%d（已就绪=%d）并发=%d\n",
		plan.CategoriesCount, len(targets), plan.AlreadyMultiview, workers)

	started := time.Now()
	var cursor atomic.Int64
	var doneCount atomic.Int64
	var okCount atomic.Int64
	var failCount atomic.Int64
	var consecutiveNonTransient atomic.Int64
	var wg sync.WaitGroup
	var failMu sync.Mutex
	var failures []string

	batchCtx, cancelBatch := context.WithCancel(ctx)
	defer cancelBatch()

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				if batchCtx.Err() != nil {
					return
				}
				idx := int(cursor.Add(1) - 1)
				if idx >= len(targets) {
					return
				}
				sku := targets[idx]
				_, gErr := srv.GenerateOneJdSkuMultiview(batchCtx, sku, server.JdMultiviewCLIReq(*labelMode), *actor, "127.0.0.1")
				if gErr != nil {
					failCount.Add(1)
					msg := gErr.Error()
					failMu.Lock()
					if len(failures) < 30 {
						failures = append(failures, fmt.Sprintf("id=%d sku=%s err=%s", sku.ID, sku.SkuID, msg))
					}
					failMu.Unlock()
					low := strings.ToLower(msg)
					isTransient := strings.Contains(low, "429") || strings.Contains(low, "timeout") || strings.Contains(low, "deadline") || strings.Contains(low, "502") || strings.Contains(low, "503") || strings.Contains(low, "eof")
					if !isTransient {
						if consecutiveNonTransient.Add(1) >= 6 {
							log.Printf("⚠️ 连续出现 6 条非瞬态生图失败，提前终止批量任务：%s", msg)
							cancelBatch()
						}
					} else {
						consecutiveNonTransient.Store(0)
					}
				} else {
					consecutiveNonTransient.Store(0)
					okCount.Add(1)
				}
				curDone := doneCount.Add(1)
				if curDone%10 == 0 || int(curDone) == len(targets) {
					fmt.Printf("⏳ 进度：%d / %d（成功 %d · 失败 %d · 已耗时 %s）\n",
						curDone, len(targets), okCount.Load(), failCount.Load(), time.Since(started).Round(time.Second))
				}
			}
		}()
	}
	wg.Wait()

	scope := fmt.Sprintf("按 %s 每类目最多 %d 条", *categoryLevel, *perLimit)
	st.RecordBizLog("jd_graphic", 0, "", 2, *actor, "批量生成16:9多视图", scope,
		fmt.Sprintf("计划%d / 成功%d / 失败%d", len(targets), okCount.Load(), failCount.Load()))

	fmt.Printf("✅ 批量任务结束：计划=%d 成功=%d 失败=%d 总耗时=%s\n",
		len(targets), okCount.Load(), failCount.Load(), time.Since(started).Round(time.Second))
	for _, f := range failures {
		fmt.Println("   失败明细:", f)
	}
	if failCount.Load() > 0 && okCount.Load() == 0 {
		os.Exit(1)
	}
}
