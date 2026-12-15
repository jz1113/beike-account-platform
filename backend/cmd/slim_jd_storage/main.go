package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"meituan-novel-backend/internal/server"
	"meituan-novel-backend/internal/store"
)

func main() {
	dataDir := flag.String("data-dir", "", "平台 data 根目录路径覆盖（默认遵循 store.RuntimeConfig）")
	dbPath := flag.String("db-path", "", "SQLite 数据库路径覆盖（默认遵循 store.RuntimeConfig）")
	databaseURL := flag.String("database-url", "", "PostgreSQL DATABASE_URL 连接串（默认读取环境变量）")
	dryRun := flag.Bool("dry-run", false, "仅预演统计待瘦身、清理和补传数量，不做物理改动")
	cleanBackups := flag.Bool("clean-backups", false, "压缩保留最新 1 份 SQLite 备份为 .db.gz 并清理其余历史未压缩 .db 备份")
	syncCloud := flag.Bool("sync-cloud", false, "若已配置并开启对象存储，将存量资产与多视图补传上云")
	enforceQuota := flag.Bool("enforce-quota", true, "迁移后执行本地热缓存 3GB LRU 配额巡检")
	importDir := flag.String("import-dir", "", "可选：先从指定本机资产库目录执行视觉资产导入（例如 /Volumes/H/种草图文资产库）")
	sourceBatch := flag.String("source-batch", "", "导入批次名（留空默认取 import-dir 目录名）")
	replaceAll := flag.Bool("replace-all", false, "配合 -import-dir 使用：清空旧视觉资产后原子全量替换导入")
	flag.Parse()

	cfg := store.RuntimeConfig(strings.TrimSpace(*dbPath), strings.TrimSpace(*databaseURL))
	if trimmedDataDir := strings.TrimSpace(*dataDir); trimmedDataDir != "" {
		absDataDir, err := filepath.Abs(trimmedDataDir)
		if err != nil {
			log.Fatalf("解析 data-dir 失败: %v", err)
		}
		cfg.DataDir = absDataDir
	}

	st, err := store.NewWithConfig(cfg)
	if err != nil {
		log.Fatalf("打开数据库失败: %v", err)
	}
	defer st.Close()

	srv := server.New(st, "slim-jd-storage-cli", "")
	if trimmedImport := strings.TrimSpace(*importDir); trimmedImport != "" {
		impRes, code, impErr := srv.ImportVisualAssetsFromDir(trimmedImport, strings.TrimSpace(*sourceBatch), *replaceAll)
		if impErr != nil {
			log.Fatalf("导入视觉资产失败 (code=%d): %v", code, impErr)
		}
		impOut, _ := json.MarshalIndent(impRes, "", "  ")
		fmt.Println("=== IMPORT_RESULT ===")
		fmt.Println(string(impOut))
	}
	result, err := srv.SlimAndSyncJdStorage(context.Background(), server.SlimAndSyncJdStorageOptions{
		DryRun:       *dryRun,
		CleanBackups: *cleanBackups,
		SyncCloud:    *syncCloud,
		EnforceQuota: *enforceQuota,
	})
	if err != nil {
		log.Fatalf("执行存量瘦身迁移失败: %v", err)
	}

	out, _ := json.MarshalIndent(result, "", "  ")
	fmt.Println(string(out))
	if len(result.Errors) > 0 {
		os.Exit(2)
	}
}
