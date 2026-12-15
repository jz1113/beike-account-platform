package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"path/filepath"
	"strings"

	"meituan-novel-backend/internal/server"
	"meituan-novel-backend/internal/store"
)

func main() {
	dbPath := flag.String("db", "data/novel.db", "SQLite 主库路径")
	dataDir := flag.String("data-dir", "data", "数据根目录（store 内部自动挂载 <data-dir>/uploads）")
	bundle := flag.String("bundle", "/Volumes/H/种草摄影剧本库/导出汇总/摄影剧本汇总包.json", "摄影剧本汇总包 JSON 路径")
	sourceRoots := flag.String("source-roots", "/Volumes/H/种草摄影剧本库/实拍空镜库/运动户外_上衣类", "H 盘实拍空镜目录（逗号分隔）")
	personasDir := flag.String("personas-dir", "/Volumes/H/种草摄影剧本库/人物资产池", "16:9 人物多视图资产池根目录")
	sourceBatch := flag.String("batch", "v3_director_hybrid_sync", "导入批次标识")
	syncSkills := flag.Bool("sync-skills", true, "是否顺带同步内置 7 大京东技能版本")
	flag.Parse()

	absDB, _ := filepath.Abs(*dbPath)
	absData, _ := filepath.Abs(*dataDir)
	st, err := store.NewWithConfig(store.Config{
		DBPath:  absDB,
		DataDir: absData,
	})
	if err != nil {
		log.Fatalf("初始化数据库失败: %v", err)
	}
	defer st.Close()

	srv := server.New(st, "", "")
	roots := make([]string, 0)
	for _, r := range strings.Split(*sourceRoots, ",") {
		if t := strings.TrimSpace(r); t != "" {
			roots = append(roots, t)
		}
	}
	summary, err := srv.ImportJdHybridLibraryLocal(*bundle, roots, *personasDir, *sourceBatch)
	if err != nil {
		log.Fatalf("同步 H 盘混合视觉资产失败: %v", err)
	}
	if *syncSkills {
		if _, sErr := server.EnsureBuiltinCenterSkills(st, "admin"); sErr != nil {
			log.Printf("警告：同步内置技能失败: %v", sErr)
		}
	}
	out, _ := json.MarshalIndent(summary, "", "  ")
	fmt.Println(string(out))
}
