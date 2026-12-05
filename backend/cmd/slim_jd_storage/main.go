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
	dataDir := flag.String("data-dir", "./data", "平台 data 根目录路径（其下包含 uploads/）")
	dbPath := flag.String("db-path", "./data/novel.db", "SQLite 数据库路径")
	dryRun := flag.Bool("dry-run", false, "仅预演统计待瘦身、清理和补传数量，不做物理改动")
	cleanBackups := flag.Bool("clean-backups", false, "压缩保留最新 1 份 SQLite 备份为 .db.gz 并清理其余历史未压缩 .db 备份")
	syncCloud := flag.Bool("sync-cloud", false, "若已配置并开启对象存储，将存量资产与多视图补传上云")
	enforceQuota := flag.Bool("enforce-quota", true, "迁移后执行本地热缓存 3GB LRU 配额巡检")
	flag.Parse()

	absDataDir, err := filepath.Abs(strings.TrimSpace(*dataDir))
	if err != nil {
		log.Fatalf("解析 data-dir 失败: %v", err)
	}
	absDBPath, err := filepath.Abs(strings.TrimSpace(*dbPath))
	if err != nil {
		log.Fatalf("解析 db-path 失败: %v", err)
	}

	st, err := store.NewWithConfig(store.Config{
		DBPath:  absDBPath,
		DataDir: absDataDir,
	})
	if err != nil {
		log.Fatalf("打开数据库失败: %v", err)
	}
	defer st.Close()

	srv := server.New(st, "slim-jd-storage-cli", "")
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
