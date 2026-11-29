package server

import (
	"encoding/json"
	"net/http"
	"testing"

	"meituan-novel-backend/internal/model"
)

func TestAdminSupplierDirectoryRetainsPermissionsAndFields(t *testing.T) {
	s, st, secret := setupTestServer(t)
	api := s.Handler()
	admin, err := st.GetUserByID(1)
	if err != nil {
		t.Fatal(err)
	}
	operator := mustCreateTestUser(t, st, model.User{Username: "directory_operator", Role: "biz_lead", BizLine: "quark_account"}, "Test@12345")
	const path = "/api/admin/suppliers-overview"
	for token, want := range map[string]int{"": http.StatusUnauthorized, makeAuthToken(t, secret, operator): http.StatusForbidden, makeAuthToken(t, secret, admin): http.StatusOK} {
		res := doJSONRequest(t, api, http.MethodGet, path+"?view=organizations", token, nil)
		if res.Code != want {
			t.Fatalf("机构视图返回 %d，预期 %d", res.Code, want)
		}
		if want != http.StatusOK {
			continue
		}
		var directory, full struct{ Data map[string]json.RawMessage }
		if err := json.Unmarshal(res.Body.Bytes(), &directory); err != nil {
			t.Fatal(err)
		}
		all := doJSONRequest(t, api, http.MethodGet, path, token, nil)
		if err := json.Unmarshal(all.Body.Bytes(), &full); err != nil {
			t.Fatal(err)
		}
		if len(directory.Data) != 2 || full.Data["users"] == nil {
			t.Fatal("机构和人员视图字段异常")
		}
		for _, field := range []string{"organizations", "groups"} {
			if directory.Data[field] == nil || string(directory.Data[field]) != string(full.Data[field]) {
				t.Fatalf("机构视图字段不一致：%s", field)
			}
		}
	}
}
