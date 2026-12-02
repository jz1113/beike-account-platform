package server

import (
	"encoding/json"
	"net/http"
	"testing"

	"meituan-novel-backend/internal/model"
)

func TestWorkplaceSummaryPermissionsAndFields(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()
	admin, err := st.GetUserByID(1)
	if err != nil {
		t.Fatal(err)
	}
	adminToken := makeAuthToken(t, secret, admin)
	member := mustCreateTestUser(t, st, model.User{Username: "workplace_lead", Role: "biz_lead", BizLine: "jd_graphic"}, "Test@12345")
	memberToken := makeAuthToken(t, secret, member)
	for _, path := range []string{"/api/dashboard/stats", "/api/admin/suppliers-overview"} {
		summary := path + "?view=summary"
		for token, status := range map[string]int{"": http.StatusUnauthorized, memberToken: http.StatusForbidden, adminToken: http.StatusOK} {
			got := doJSONRequest(t, h, http.MethodGet, summary, token, nil)
			if got.Code != status {
				t.Fatalf("%s 返回 %d，预期 %d，响应 %s", path, got.Code, status, got.Body.String())
			}
			if status != http.StatusOK {
				continue
			}
			var slim, full struct{ Data map[string]json.RawMessage }
			if err := json.Unmarshal(got.Body.Bytes(), &slim); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(doJSONRequest(t, h, http.MethodGet, path, token, nil).Body.Bytes(), &full); err != nil {
				t.Fatal(err)
			}
			fields := 17
			if path == "/api/admin/suppliers-overview" {
				fields = 1
			}
			if len(slim.Data) != fields || len(full.Data) <= fields {
				t.Fatalf("%s 汇总返回 %d 个字段，完整版 %d", path, len(slim.Data), len(full.Data))
			}
			for field, v := range slim.Data {
				if string(v) != string(full.Data[field]) {
					t.Fatalf("%s 指标 %s 和完整版不一致", path, field)
				}
			}
		}
	}
}
