package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"meituan-novel-backend/internal/model"
)

func TestQuarkAccountTracksContractAndSupplierScope(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	handler := srv.Handler()
	org, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "分项测试机构", Kind: "SUPPLIER", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	user, err := st.CreateUser(model.User{
		Username: "test_tracks_scope", Nickname: "分项测试", Role: "biz_uploader",
		BizLine: "quark_supplier", OrgID: org, Status: 1,
	}, "test-tracks-password")
	if err != nil {
		t.Fatal(err)
	}
	other, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "另一个测试机构", Kind: "SUPPLIER", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	batch, err := st.SubmitSingleQuarkAccount(other, 0, 1, "测试", []string{
		"2026-11-27", "测试账号", "TRACKS_TEST", "https://www.douyin.com/user/MS4wLjABAAAAtracks111",
		"2.5w", "60", "影视", "测试",
	})
	if err != nil || batch.Accepted != 1 {
		t.Fatalf("无法创建另一个机构的测试账号：%v", err)
	}
	admin, err := st.GetUserByID(1)
	if err != nil {
		t.Fatal(err)
	}
	read := func(query, token string) map[string]int {
		t.Helper()
		resp := doJSONRequest(t, handler, http.MethodGet, "/api/quark/accounts/summary"+query, token, nil)
		var envelope struct {
			Data map[string]int `json:"data"`
		}
		if resp.Code != http.StatusOK || json.Unmarshal(resp.Body.Bytes(), &envelope) != nil || envelope.Data == nil {
			t.Fatalf("统计路由响应无效，HTTP %d", resp.Code)
		}
		return envelope.Data
	}
	full := read("", makeAuthToken(t, secret, admin))
	if _, ok := full["dedupKeyCount"]; !ok || full["total"] != 1 {
		t.Fatalf("旧版完整汇总未保留，结果 %+v", full)
	}
	tracks := read("?view=tracks", makeAuthToken(t, secret, admin))
	if len(tracks) != 6 || tracks["total"] != 1 || tracks["pendingReview"] != 1 {
		t.Fatalf("分项汇总结果有误：%+v", tracks)
	}
	scoped := read(fmt.Sprintf("?view=tracks&orgId=%d", other), makeAuthToken(t, secret, user))
	if len(scoped) != 6 || scoped["total"] != 0 {
		t.Fatalf("供应商应仅读取本机构计数：%+v", scoped)
	}
}
