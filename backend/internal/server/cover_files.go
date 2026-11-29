package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// handleServeCoverFile 安全返回云图投递或上传的美团小说封面文件
func (s *Server) handleServeCoverFile(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(strings.TrimSpace(r.PathValue("name")))
	if name == "" || name == "." || name == ".." {
		http.NotFound(w, r)
		return
	}
	u := getCurrentUser(r)
	if u == nil || (u.Role != "admin" && !u.HasProject("meituan_novel")) {
		http.NotFound(w, r)
		return
	}
	orgID := int64(0)
	if u.IsExternalSupplier() {
		orgID = u.OrgID
		if orgID <= 1 {
			http.NotFound(w, r)
			return
		}
	}
	if !s.store.CanReadBookCover("/api/covers/"+name, orgID) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	fullPath := filepath.Join(s.store.DataDir(), "covers", name)
	if _, err := os.Stat(fullPath); err != nil {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, fullPath)
}
