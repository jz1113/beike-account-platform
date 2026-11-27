package main

import (
	"flag"
	"log"
	"net/http"
	"os"

	"meituan-novel-backend/internal/server"
	"meituan-novel-backend/internal/store"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP 服务监听地址")
	dbPath := flag.String("db", "./data/novel.db", "SQLite 数据库文件路径")
	staticDir := flag.String("static", "../dist", "前端打包产物目录（可选）")
	flag.Parse()

	jwtSecret := os.Getenv("NOVEL_JWT_SECRET")
	if jwtSecret == "" {
		jwtSecret = "meituan-novel-admin-hmac-secret-2026"
	}

	st, err := store.New(*dbPath)
	if err != nil {
		log.Fatalf("初始化数据库失败: %v", err)
	}
	defer st.Close()

	srv := server.New(st, jwtSecret, *staticDir)
	log.Printf("贝壳AIGC内容管理平台 Go 后端已启动，监听地址: http://127.0.0.1%s", *addr)
	if err := http.ListenAndServe(*addr, srv.Handler()); err != nil {
		log.Fatalf("HTTP 服务异常退出: %v", err)
	}
}
