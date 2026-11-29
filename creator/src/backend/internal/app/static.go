package app

import (
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

func userWorkspaceRequest(cfg config.Config, r *http.Request) (*http.Request, bool) {
	if cfg.Enterprise != nil {
		if ent, err := cfg.Enterprise.AuthenticateRequest(r.Context(), r); err == nil && ent != nil {
			if !ent.YuntuEnabled {
				return r, false
			}
			ctx := httpx.WithEnterpriseIdentity(r.Context(), ent.AccountType, ent.Role)
			ctx = httpx.WithWorkspace(ctx, ent.WorkspaceID)
			return r.WithContext(httpx.WithUserID(ctx, ent.YuntuUserID)), true
		}
	}
	identity, ok := auth.AuthenticateUserRequest(cfg, r)
	if !ok {
		return r, false
	}
	ctx := httpx.WithWorkspace(r.Context(), identity.WorkspaceID)
	return r.WithContext(httpx.WithUserID(ctx, identity.UserID)), true
}

func protect(cfg config.Config, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if signedIn, ok := userWorkspaceRequest(cfg, r); ok {
			if admin, _ := httpx.EnterpriseAdmin(signedIn.Context()); cfg.Enterprise != nil && !admin && signedIn.Header.Get("x-storage-config") != "" {
				signedIn = signedIn.Clone(signedIn.Context())
				signedIn.Header.Del("x-storage-config")
			}
			next.ServeHTTP(w, signedIn)
			return
		}
		if cfg.Enterprise != nil {
			httpx.WriteJSON(w, http.StatusUnauthorized, map[string]any{
				"success": false,
				"error":   "未登录账号或暂无创作空间使用权限",
			})
			return
		}
		if cfg.AccessToken == "" {
			httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]any{
				"success": false,
				"error":   "服务端未配置访问令牌，请联系管理员",
			})
			return
		}
		if !httpx.Authorized(r, cfg) {
			httpx.WriteJSON(w, http.StatusUnauthorized, map[string]any{
				"success": false,
				"error":   "未授权：访问令牌缺失或无效",
			})
			return
		}
		workspace, ok := httpx.ResolveWorkspace(r, cfg)
		if !ok {
			httpx.WriteJSON(w, http.StatusUnauthorized, map[string]any{
				"success": false,
				"error":   "缺少工作区密钥",
			})
			return
		}
		next.ServeHTTP(w, r.WithContext(httpx.WithWorkspace(r.Context(), workspace)))
	})
}

func withPublicCatalog(cfg config.Config, pattern string, catalog, protected http.Handler) http.Handler {
	if !cfg.Production() && cfg.Enterprise == nil {
		return protected
	}
	var public http.Handler
	switch pattern {
	case "GET /api/catalog/assets/library", "GET /api/sales/studio-assets":
		public = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Has("export") {
				protected.ServeHTTP(w, r)
				return
			}
			catalog.ServeHTTP(w, r.WithContext(httpx.WithWorkspace(r.Context(), publicCatalogWorkspace)))
		})
	case "GET /api/catalog/skills":
		if cfg.Enterprise != nil {
			public = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				catalog.ServeHTTP(w, r.WithContext(httpx.WithWorkspace(r.Context(), publicCatalogWorkspace)))
			})
		} else {
			// The frontend merges in its bundled public skills.
			public = publicCatalogResponse(map[string]any{"success": true, "skills": []any{}, "hiddenOfficialRecipes": []any{}})
		}
	case "GET /api/sales/scripts":
		public = publicCatalogResponse(map[string]any{"success": true, "items": []any{}})
	default:
		return protected
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet || (cfg.Enterprise == nil && httpx.Authorized(r, cfg)) {
			protected.ServeHTTP(w, r)
			return
		}
		if signedIn, ok := userWorkspaceRequest(cfg, r); ok {
			catalog.ServeHTTP(w, signedIn)
			return
		}
		public.ServeHTTP(w, r)
	})
}

func publicCatalogResponse(body map[string]any) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, body)
	})
}

func health(cfg config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if probe := r.Header.Get("X-Beike-Launch-Probe"); probe != "" {
			if !httpx.TokenMatches(probe, cfg.Environment("BEIKE_LAUNCH_PROBE")) {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("X-Beike-Launch-Ready", "1")
		}
		body := map[string]any{"success": true, "ok": true}
		if session := httpx.MediaSession(r, cfg); session != nil {
			body["mediaSession"] = session
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(body)
	}
}

// Vite 的内容指纹随构建产物变化，跨工作区返回时可直接复用这些资源。
var fingerprintedAsset = regexp.MustCompile(`^/assets/[^/]+-[A-Za-z0-9_-]{8}\.(js|css)$`)

func staticHandler(cfg config.Config) http.Handler {
	dist := cfg.WebDistDir
	indexPath := filepath.Join(dist, "index.html")
	serveIndex := func(w http.ResponseWriter, r *http.Request) {
		index, err := os.ReadFile(indexPath)
		if err != nil {
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "前端构建产物暂不可用", http.StatusServiceUnavailable)
			return
		}
		writeIndex(w, r, cfg, index)
	}
	fileServer := http.FileServer(http.Dir(dist))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			serveIndex(w, r)
			return
		}
		target, ok := withinDist(dist, r.URL.Path)
		if !ok {
			http.NotFound(w, r)
			return
		}
		info, err := os.Stat(target)
		if err == nil && !info.IsDir() {
			if fingerprintedAsset.MatchString(r.URL.Path) {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			fileServer.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api") || strings.HasPrefix(r.URL.Path, "/storage") ||
			strings.HasPrefix(r.URL.Path, "/assets/") || strings.HasPrefix(r.URL.Path, "/inspirations/") ||
			filepath.Ext(r.URL.Path) != "" {
			http.NotFound(w, r)
			return
		}
		serveIndex(w, r)
	})
}

func firstForwardedProto(raw string) string {
	if raw == "" {
		return ""
	}
	first, _, _ := strings.Cut(raw, ",")
	return strings.TrimSpace(first)
}

func writeIndex(w http.ResponseWriter, r *http.Request, cfg config.Config, index []byte) {
	if cfg.Enterprise == nil {
		if cfg.Production() && cfg.PublicWeb {
			if r.TLS != nil || strings.EqualFold(firstForwardedProto(r.Header.Get("X-Forwarded-Proto")), "https") {
				httpx.IssuePublicSession(w, r, cfg)
			}
		} else if shouldIssueIndexCookie(r, cfg) {
			http.SetCookie(w, &http.Cookie{
				Name:     "app_token",
				Value:    url.QueryEscape(cfg.AccessToken),
				Path:     "/",
				MaxAge:   60 * 60 * 24 * 30,
				HttpOnly: cfg.Production(),
				Secure:   cfg.Production() || r.TLS != nil || strings.EqualFold(firstForwardedProto(r.Header.Get("X-Forwarded-Proto")), "https"),
				SameSite: http.SameSiteLaxMode,
			})
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(index)
}

func shouldIssueIndexCookie(r *http.Request, cfg config.Config) bool {
	if cfg.AccessToken == "" {
		return false
	}
	if !cfg.Production() || httpx.Authorized(r, cfg) {
		return true
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		host = strings.TrimSpace(r.RemoteAddr)
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil || !ip.IsLoopback() {
		return false
	}
	if strings.TrimSpace(r.Header.Get("X-Forwarded-For")) != "" || strings.TrimSpace(r.Header.Get("X-Real-IP")) != "" {
		return strings.TrimSpace(r.Header.Get("X-Beike-Web-User")) != ""
	}
	return true
}

func withinDist(dist, requestPath string) (string, bool) {
	rel := strings.TrimPrefix(path.Clean("/"+requestPath), "/")
	target := filepath.Join(dist, filepath.FromSlash(rel))
	back, err := filepath.Rel(dist, target)
	if err != nil || back == ".." || strings.HasPrefix(back, ".."+string(os.PathSeparator)) {
		return "", false
	}
	return target, true
}
