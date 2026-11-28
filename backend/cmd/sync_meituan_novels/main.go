package main

import (
	"compress/gzip"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

type bookBundle struct {
	Book     model.Book      `json:"book"`
	Volumes  []model.Volume  `json:"volumes"`
	Chapters []model.Chapter `json:"chapters"`
}

type novelSnapshot struct {
	ExportedAt string                    `json:"exportedAt"`
	Config     model.SystemConfig        `json:"config"`
	PullConfig *model.PlatformPullConfig `json:"pullConfig,omitempty"`
	Books      []bookBundle              `json:"books"`
}

func main() {
	exportJSON := flag.String("export-json", "", "导出本地小说库为 gzip JSON 文件路径")
	dbPath := flag.String("db", "./data/novel.db", "本地 SQLite 数据库路径（export 模式使用）")
	importJSON := flag.String("import-json", "", "从 gzip JSON 导入小说数据包到远端库")
	targetPG := flag.String("target-pg", "", "远端 PostgreSQL 连接串（默认读取 TARGET_PG 或 DATABASE_URL，import 模式使用）")
	dataDir := flag.String("data-dir", "/mnt/data/beike-aigc/data", "数据目录（落盘 novels/*.txt 与 manifest.json）")
	gatewayHost := flag.String("gateway-host", "", "可选覆盖美团对外网关域名（如 api.beikeagc.online）")
	gatewayProto := flag.String("gateway-proto", "https", "协议（https/http）")
	flag.Parse()

	if *exportJSON != "" {
		runExport(*dbPath, *dataDir, *exportJSON)
		return
	}
	if *importJSON != "" {
		pgDSN := strings.TrimSpace(*targetPG)
		if pgDSN == "" {
			pgDSN = strings.TrimSpace(os.Getenv("TARGET_PG"))
		}
		if pgDSN == "" {
			pgDSN = strings.TrimSpace(os.Getenv("DATABASE_URL"))
		}
		runImport(*importJSON, pgDSN, *dataDir, *gatewayHost, *gatewayProto)
		return
	}
	log.Fatal("请指定 -export-json 或 -import-json 参数")
}

func runExport(dbPath, dataDir, outPath string) {
	st, err := store.NewWithConfig(store.Config{DBPath: dbPath, DataDir: dataDir})
	if err != nil {
		log.Fatalf("打开本地 SQLite 失败: %v", err)
	}
	defer st.Close()

	cfg, err := st.GetConfig()
	if err != nil {
		log.Fatalf("读取系统配置 configs 失败: %v", err)
	}
	pullCfg, _ := st.GetPlatformPullConfig("meituan_novel")
	books, err := st.ListBooks(false)
	if err != nil {
		log.Fatalf("读取书籍列表失败: %v", err)
	}

	snap := novelSnapshot{
		ExportedAt: "meituan-novel-bundle",
		Config:     cfg,
		PullConfig: pullCfg,
		Books:      make([]bookBundle, 0, len(books)),
	}
	totalChapters := 0
	for _, bk := range books {
		vols, err := st.ListVolumes(bk.BookID)
		if err != nil {
			log.Fatalf("读取 %s 卷列表失败: %v", bk.BookID, err)
		}
		chs, err := st.ListChapters(bk.BookID)
		if err != nil {
			log.Fatalf("读取 %s 章节列表失败: %v", bk.BookID, err)
		}
		totalChapters += len(chs)
		snap.Books = append(snap.Books, bookBundle{
			Book:     bk,
			Volumes:  vols,
			Chapters: chs,
		})
	}

	f, err := os.Create(outPath)
	if err != nil {
		log.Fatalf("创建导出文件失败: %v", err)
	}
	defer f.Close()
	gw := gzip.NewWriter(f)
	enc := json.NewEncoder(gw)
	if err := enc.Encode(snap); err != nil {
		log.Fatalf("编码小说数据包失败: %v", err)
	}
	if err := gw.Close(); err != nil {
		log.Fatalf("写入 gzip 尾帧失败: %v", err)
	}
	fi, _ := os.Stat(outPath)
	fmt.Printf("导出完成：%d 本书 / %d 章节 -> %s (%.2f MB)\n",
		len(snap.Books), totalChapters, outPath, float64(fi.Size())/(1024*1024))
}

func runImport(inPath, pgURL, dataDir, gatewayHost, gatewayProto string) {
	if strings.TrimSpace(pgURL) == "" {
		log.Fatal("import 模式必须提供 -target-pg")
	}
	f, err := os.Open(inPath)
	if err != nil {
		log.Fatalf("打开小说数据包失败: %v", err)
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		log.Fatalf("解析 gzip 失败: %v", err)
	}
	defer gr.Close()

	var snap novelSnapshot
	if err := json.NewDecoder(gr).Decode(&snap); err != nil {
		log.Fatalf("反序列化数据包失败: %v", err)
	}

	st, err := store.NewWithConfig(store.Config{
		DatabaseURL: pgURL,
		DataDir:     dataDir,
	})
	if err != nil {
		log.Fatalf("连接远端 PostgreSQL 失败: %v", err)
	}
	defer st.Close()

	if strings.TrimSpace(gatewayHost) != "" {
		snap.Config.Host = strings.TrimSpace(gatewayHost)
	}
	if strings.TrimSpace(gatewayProto) != "" {
		snap.Config.Protocol = strings.TrimSpace(gatewayProto)
	}
	if err := st.UpdateConfig(snap.Config); err != nil {
		log.Fatalf("写入网关 configs 失败: %v", err)
	}
	if snap.PullConfig != nil {
		pc := *snap.PullConfig
		if strings.TrimSpace(gatewayHost) != "" {
			pc.Host = strings.TrimSpace(gatewayHost)
		}
		if strings.TrimSpace(gatewayProto) != "" {
			pc.Protocol = strings.TrimSpace(gatewayProto)
		}
		if _, err := st.SavePlatformPullConfig(pc); err != nil {
			log.Fatalf("写入分业务网关 platform_pull_configs 失败: %v", err)
		}
	}

	importedBooks := 0
	importedVolumes := 0
	importedChapters := 0
	for _, bundle := range snap.Books {
		bk := bundle.Book
		if bk.UploaderName == "" {
			bk.UploaderName = "金卓"
		}
		if err := st.SaveBook(bk); err != nil {
			log.Fatalf("写入书籍 %s 失败: %v", bk.BookID, err)
		}
		for _, v := range bundle.Volumes {
			if err := st.SaveVolume(v); err != nil {
				log.Fatalf("写入卷 %s/%s 失败: %v", bk.BookID, v.VolumeID, err)
			}
			importedVolumes++
		}
		for _, ch := range bundle.Chapters {
			if err := st.SaveChapter(ch); err != nil {
				log.Fatalf("写入章节 %s/%s 失败: %v", bk.BookID, ch.ChapterID, err)
			}
			importedChapters++
		}
		importedBooks++
	}
	if err := st.SyncAllBookTxtManifest(); err != nil {
		log.Fatalf("生成 novels/manifest.json 失败: %v", err)
	}
	fmt.Printf("导入完成：%d 本书 / %d 卷 / %d 章节；TXT 目录: %s\n",
		importedBooks, importedVolumes, importedChapters, st.NovelsDir())
}
