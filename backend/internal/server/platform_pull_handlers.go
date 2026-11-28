package server

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"meituan-novel-backend/internal/model"
)

func platformChannelLabel(bizLine string) string {
	switch bizLine {
	case "meituan_novel":
		return "美团-小说业务"
	case "quark_account":
		return "阿里-夸克引入"
	case "jd_graphic":
		return "京东-图文业务"
	case "jd_video":
		return "京东-视频业务"
	default:
		return "其他合作平台"
	}
}

func (s *Server) handleListPlatformPullConfigs(w http.ResponseWriter, _ *http.Request) {
	list, err := s.store.ListPlatformPullConfigs()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询平台拉取网关配置失败")
		return
	}
	writeOK(w, list)
}

func (s *Server) handleSavePlatformPullConfig(w http.ResponseWriter, r *http.Request) {
	bizLine := strings.TrimSpace(r.PathValue("bizLine"))
	var req model.PlatformPullConfig
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if bizLine != "" {
		req.BizLine = bizLine
	}
	saved, err := s.store.SavePlatformPullConfig(req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.RecordBizLog(
		saved.BizLine,
		1,
		"平台管理部",
		0,
		s.actorNameForLog(r),
		"config",
		"更新平台拉取网关配置："+platformChannelLabel(saved.BizLine),
		fmt.Sprintf("%s://%s（启用=%v，严格验签=%v）", saved.Protocol, saved.Host, saved.Enabled, saved.StrictSignCheck),
	)
	writeOK(w, saved)
}

func (s *Server) handleGetPlatformPullDoc(w http.ResponseWriter, r *http.Request) {
	bizLine := strings.TrimSpace(r.PathValue("bizLine"))
	cfg, err := s.store.GetPlatformPullConfig(bizLine)
	if err != nil || cfg == nil {
		writeErr(w, http.StatusNotFound, "该业务暂未开通标准三方拉取网关")
		return
	}
	masked := r.URL.Query().Get("masked") == "1" || strings.EqualFold(r.URL.Query().Get("masked"), "true")
	filename, markdown := BuildPlatformIntegrationDoc(*cfg, masked)
	writeOK(w, map[string]interface{}{
		"bizLine":  cfg.BizLine,
		"filename": filename,
		"masked":   masked,
		"markdown": markdown,
	})
}

func (s *Server) handleDownloadPlatformPullDoc(w http.ResponseWriter, r *http.Request) {
	bizLine := strings.TrimSpace(r.PathValue("bizLine"))
	cfg, err := s.store.GetPlatformPullConfig(bizLine)
	if err != nil || cfg == nil {
		writeErr(w, http.StatusNotFound, "该业务暂未开通标准三方拉取网关")
		return
	}
	masked := r.URL.Query().Get("masked") == "1" || strings.EqualFold(r.URL.Query().Get("masked"), "true")
	filename, markdown := BuildPlatformIntegrationDoc(*cfg, masked)

	encodedName := url.PathEscape(filename)
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q; filename*=UTF-8''%s", filename, encodedName))
	_, _ = w.Write([]byte(markdown))
}
