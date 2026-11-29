package server

import (
	"encoding/json"
	"net/http"
	"testing"

	"meituan-novel-backend/internal/model"
)

func TestRedeemBatchDeleteRequiresAdmin(t *testing.T) {
	srv, mux, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()
	tokenFor := func(username, role string) string {
		t.Helper()
		user := mustCreateTestUser(t, st, model.User{Username: username, Nickname: username, Role: role, OrgID: 1}, "Pass123456")
		return mustSignToken(t, srv.jwtSecret, user)
	}
	admin := tokenFor("redeem_admin", "admin")
	member := tokenFor("redeem_member", "biz_uploader")

	const collection = "/api/admin/redeem-batches"
	const host = "aigc.beike.test"
	issued := doJSONReq(t, mux, http.MethodPost, collection, host, admin, nil, map[string]any{
		"name": "删除权限测试", "points": 1, "count": 1,
	})
	if issued.Code != http.StatusCreated {
		t.Fatalf("管理员签发批次状态 = %d", issued.Code)
	}
	var result struct{ Batch struct{ ID string } }
	if err := json.Unmarshal(issued.Body.Bytes(), &result); err != nil || result.Batch.ID == "" {
		t.Fatal("签发响应缺少批次标识")
	}
	path := collection + "/" + result.Batch.ID
	for _, tc := range []struct {
		name, token string
		want        int
	}{
		{"未登录", "", http.StatusUnauthorized},
		{"普通成员", member, http.StatusUnauthorized},
		{"管理员", admin, http.StatusOK},
		{"重复删除", admin, http.StatusNotFound},
	} {
		response := doJSONReq(t, mux, http.MethodDelete, path, host, tc.token, nil, nil)
		if response.Code != tc.want {
			t.Fatalf("%s删除状态 = %d，预期 %d", tc.name, response.Code, tc.want)
		}
		var out struct{ Success *bool }
		if err := json.Unmarshal(response.Body.Bytes(), &out); err != nil || out.Success == nil || *out.Success != (tc.want == http.StatusOK) {
			t.Fatalf("%s删除响应的成功标记错误", tc.name)
		}
	}
}
