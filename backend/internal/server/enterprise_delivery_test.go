package server

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	yuntuembed "beike.local/cloud/src/backend/embed"
	"meituan-novel-backend/internal/model"
)

func TestDeliveryAcrossBridgesAndReceiptRollback(t *testing.T) {
	srv, st := newWorkOrderTestServer(t)
	u, err := st.GetUserByUsername("金卓")
	if err != nil || u == nil {
		t.Fatalf("读取账号失败 %v", err)
	}
	if err := st.SaveBizRuleConfig(model.BizRuleConfig{BizLine: "jd_graphic"}); err != nil {
		t.Fatal(err)
	}
	orders, err := st.CreateBizWorkOrdersBatch([]model.BizWorkOrder{{BizLine: "jd_graphic", Title: "临时工单", SkuID: "test-sku"}})
	if err != nil {
		t.Fatal(err)
	}
	input := yuntuembed.ProjectDeliveryInput{TargetProject: "jd_graphic", WorkOrderID: strconv.FormatInt(orders[0].ID, 10), IdempotencyKey: "same", MediaItems: []yuntuembed.ProjectDeliveryMediaItem{testPngMedia("test.png")}}
	db, err := sql.Open("sqlite3", filepath.Join(filepath.Dir(st.DataDir()), "work_order_test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TRIGGER reject_receipt BEFORE UPDATE OF result_json ON delivery_idempotency BEGIN SELECT RAISE(ABORT, '临时回执失败'); END;"); err != nil {
		t.Fatal(err)
	}
	if _, err := NewYuntuBridge(srv).DeliverToProject(context.Background(), u.ID, input); err == nil {
		t.Fatal("回执保存失败时应报告失败")
	}
	wo, err := st.GetBizWorkOrder(orders[0].ID)
	if err != nil || wo.Status != "open" {
		t.Fatal("工单应回滚")
	}
	entries, err := os.ReadDir(filepath.Join(st.DataDir(), "jd"))
	if err != nil || len(entries) != 0 {
		t.Fatal("失败后应清理稿件与暂存目录")
	}
	if _, err := db.Exec("DROP TRIGGER reject_receipt"); err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		id  string
		err error
	}
	start := make(chan struct{})
	done := make(chan outcome, 4)
	for _, key := range []string{"a", "a", "b", "b"} {
		go func(key string) {
			<-start
			in := input
			in.IdempotencyKey = key
			res, err := NewYuntuBridge(srv).DeliverToProject(context.Background(), u.ID, in)
			done <- outcome{res.RecordID, err}
		}(key)
	}
	close(start)
	ids := map[string]int{}
	for i := 0; i < 4; i++ {
		v := <-done
		if v.err == nil {
			ids[v.id]++
		}
	}
	if len(ids) != 1 {
		t.Fatalf("应仅产生一份实际稿件，得到 %v", ids)
	}
	for _, n := range ids {
		if n != 2 {
			t.Fatalf("胜出键的两次提交应取得同一回执，得到 %d", n)
		}
	}
	list, err := st.ListJdContents("graphic", "", "", "", "", 0)
	if err != nil || len(list) != 1 {
		t.Fatal("并发两把幂等键不得重复建档")
	}
	entries, err = os.ReadDir(filepath.Join(st.DataDir(), "jd"))
	if err != nil || len(entries) != 1 {
		t.Fatal("只应保留一份最终附件目录")
	}
	for _, key := range []string{"a", "b"} {
		rec, err := st.FindDeliveryIdempotency(u.ID, key)
		if err != nil {
			t.Fatal(err)
		}
		if rec == nil {
			continue
		}
		input.TargetProject = "datacenter_material"
		input.WorkOrderID = ""
		input.IdempotencyKey = key
		if _, err := NewYuntuBridge(srv).DeliverToProject(context.Background(), u.ID, input); err == nil {
			t.Fatal("相同幂等键不能跨项目重复使用")
		}
	}
}

func TestManagementStaticFallback(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{"index.html": "<html>后台</html>", "umi.1234abcd.js": "window.ok=true"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	srv, _ := newWorkOrderTestServer(t)
	srv.staticDir = dir
	h := srv.Handler()
	for _, tc := range []struct {
		method, path string
		code         int
		cache        string
	}{
		{"GET", "/manage/ali/quark/accounts", 200, "no-cache"}, {"GET", "/manage/umi.1234abcd.js", 200, "public, max-age=31536000, immutable"},
		{"GET", "/manage/lost.js", 404, ""}, {"GET", "/api/unknown", 404, ""}, {"POST", "/manage/lost", 405, ""}, {"GET", "/manage?select=all", 302, ""},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.code || tc.cache != "" && w.Header().Get("Cache-Control") != tc.cache {
			t.Errorf("%s %s 状态 %d，缓存 %s", tc.method, tc.path, w.Code, w.Header().Get("Cache-Control"))
		}
		if tc.code == http.StatusFound && w.Header().Get("Location") != "/manage/?select=all" {
			t.Fatal("跳转丢失查询参数")
		}
	}
}
