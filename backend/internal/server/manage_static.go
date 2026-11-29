package server

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

var hashedStaticAssetPattern = regexp.MustCompile(`\.[0-9a-f]{8}\.(async\.)?(js|css)$`)

// 只有页面导航回退到 Umi 入口。接口或发布后缺失的静态资源须保留真实的 HTTP 状态。
func (s *Server) registerStaticRoutes(mux *http.ServeMux) {
	if s.staticDir == "" {
		return
	}
	info, err := os.Stat(s.staticDir)
	if err != nil || !info.IsDir() {
		return
	}
	fs := http.FileServer(http.Dir(s.staticDir))
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/manage" {
			target := *r.URL
			target.Path = "/manage/"
			http.Redirect(w, r, target.RequestURI(), http.StatusFound)
			return
		}
		clean := path.Clean("/" + strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/manage/"), "/"))
		if clean == "/api" || strings.HasPrefix(clean, "/api/") {
			http.NotFound(w, r)
			return
		}
		if stat, err := os.Stat(filepath.Join(s.staticDir, clean)); err == nil && !stat.IsDir() {
			switch {
			case strings.HasSuffix(clean, ".html"):
				w.Header().Set("Cache-Control", "no-cache")
			case hashedStaticAssetPattern.MatchString(clean):
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			default:
				w.Header().Set("Cache-Control", "public, max-age=3600")
			}
			r2 := r.Clone(r.Context())
			r2.URL.Path = clean
			fs.ServeHTTP(w, r2)
			return
		}
		// 管理端公开页面均为无扩展名的前端路由。
		if path.Ext(clean) != "" || strings.HasPrefix(clean, "/sign/") ||
			strings.HasPrefix(clean, "/book/") || strings.HasPrefix(clean, "/volume/") || strings.HasPrefix(clean, "/chapter/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, filepath.Join(s.staticDir, "index.html"))
	})
}
