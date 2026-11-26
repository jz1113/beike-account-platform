package quarkauth

import (
	"bytes"
	"image"
	"image/png"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"beike/internal/importtemplate"

	"github.com/xuri/excelize/v2"
)

func TestSupplierActionClaimAndConflict(t *testing.T) {
	blank := record{ID: 1, OrgID: 9, Nature: "", Platform: "抖音", URLKey: "https://www.douyin.com/user/abc", QuarkID: "", Source: sourceCustomer}
	in := SupplierRow{Nature: natureNormal, Platform: "抖音", URLKey: blank.URLKey, ExternalID: "abc", QuarkID: "q1"}
	action, target, reason := supplierAction([]record{blank}, in, 3)
	if action != "claim" || reason != "" || target.ID != 1 {
		t.Fatalf("claim: %s %s %+v", action, reason, target)
	}
	// 先被校准为高价值的客户表未认领档案，供应商提交直接自动认领并保留高价值性质。
	unclaimedHV := record{ID: 10, OrgID: 9, Nature: natureHigh, Platform: "抖音", URLKey: blank.URLKey, QuarkID: "", Source: sourceCustomer}
	action, target, reason = supplierAction([]record{unclaimedHV}, in, 3)
	if action != "claim" || reason != "" || target.ID != 10 {
		t.Fatalf("unclaimed highvalue claim: %s %s %+v", action, reason, target)
	}
	// 同机构已被自动校准为高价值的账号，供应商重新上传新模板（默认为普通账号）仍应走 update（不冲突、不掉高价值）。
	ownedHV := record{ID: 11, OrgID: 3, Nature: natureHigh, Platform: "抖音", URLKey: blank.URLKey, QuarkID: "q1", Source: sourceSupplier}
	action, target, reason = supplierAction([]record{ownedHV}, in, 3)
	if action != "update" || reason != "" || target.ID != 11 {
		t.Fatalf("owned highvalue update: %s %s %+v", action, reason, target)
	}
	owned := record{ID: 2, OrgID: 8, Nature: natureNormal, Platform: "抖音", URLKey: blank.URLKey, QuarkID: "q1", Source: sourceSupplier}
	action, _, reason = supplierAction([]record{owned}, in, 3)
	if reason != "该账号已由其他机构登记" {
		t.Fatal(action, reason)
	}
	other := record{ID: 4, OrgID: 3, Nature: natureHigh, Platform: "小红书", URLKey: "https://www.xiaohongshu.com/user/profile/z", QuarkID: "q1", Source: sourceSupplier}
	action, _, reason = supplierAction([]record{other}, in, 3)
	if reason != "夸克ID已存在" {
		t.Fatal(action, reason)
	}
}

func TestNormalizeCustomerFileWinnersAndDateRange(t *testing.T) {
	tOld := time.Date(2026, 11, 10, 9, 0, 0, 0, shanghai())
	tNew := time.Date(2026, 11, 19, 10, 0, 0, 0, shanghai())
	rows := []CustomerRow{
		{RowNo: 2, Platform: "抖音", URLKey: "https://www.douyin.com/user/u1", SubmitAt: &tNew, AuthDouyin: "授权成功"},
		{RowNo: 3, Platform: "抖音", URLKey: "https://www.douyin.com/user/u1", SubmitAt: &tOld, AuthDouyin: "授权失败"},
		{RowNo: 4, Platform: "抖音", URLKey: "https://www.douyin.com/user/u2", SubmitAt: &tOld, AuthDouyin: "授权失败"},
		{RowNo: 5, Platform: "抖音", URLKey: "https://www.douyin.com/user/u2", SubmitAt: &tOld, AuthDouyin: "授权成功"},
	}
	got := normalizeCustomerFileWinners(rows)
	if got[0].AuthDouyin != "授权成功" || got[1].AuthDouyin != "授权成功" {
		t.Fatalf("expected newer submit time to win: %+v", got[:2])
	}
	if got[2].AuthDouyin != "授权成功" || got[3].AuthDouyin != "授权成功" {
		t.Fatalf("expected later row on tie to win: %+v", got[2:])
	}

	where := []string{"1=1"}
	args := []any{}
	q := url.Values{
		"submit_auth_start": {"2026-11-01"},
		"submit_auth_end":   {"2026-11-26"},
		"linked_start":      {"2026-11-10"},
	}
	if err := appendQuarkDateFilters(q, &where, &args, "a.submit_auth_at", "a.linked_at"); err != nil {
		t.Fatal(err)
	}
	if len(args) != 3 || len(where) != 4 {
		t.Fatalf("unexpected filter output: where=%v args=%v", where, args)
	}
	bad := url.Values{"submit_auth_start": {"2026-11-26"}, "submit_auth_end": {"2026-11-01"}}
	if err := appendQuarkDateFilters(bad, &where, &args, "a.submit_auth_at", "a.linked_at"); err == nil {
		t.Fatal("expected reversed date range to fail")
	}
}

func TestCustomerHitsPreserveAllCandidates(t *testing.T) {
	rows := []record{
		{ID: 1, Nature: natureNormal, Platform: "抖音", URLKey: "https://www.douyin.com/user/abc", ExternalID: "abc"},
		{ID: 2, Nature: natureHigh, Platform: "抖音", URLKey: "https://www.douyin.com/user/abc", ExternalID: "abc"},
		{ID: 3, Nature: natureNormal, Platform: "抖音", URLKey: "https://www.douyin.com/user/other", ExternalID: "abc"},
	}
	// 数据校准必须严格以主页链接为准，不同主页即使 ExternalID 相同也不得误匹配。
	hits := customerHits(rows, CustomerRow{Platform: "抖音", URLKey: "https://www.douyin.com/user/abc", ExternalID: "abc"})
	if len(hits) != 2 || hits[0].ID != 1 || hits[1].ID != 2 {
		t.Fatalf("%+v", hits)
	}
}

func TestParseCustomerAndSupplier(t *testing.T) {
	customer := excelize.NewFile()
	defer customer.Close()
	head := make([]any, len(customerHeaders))
	for i, name := range customerHeaders {
		head[i] = name
	}
	if err := customer.SetSheetRow("Sheet1", "A1", &head); err != nil {
		t.Fatal(err)
	}
	row := []any{"抖音", "号", "作者", "美食", "https://www.douyin.com/user/abc?from=share", "2026-10-14 14:18:44", "", "2", "授权成功", "", "", ""}
	if err := customer.SetSheetRow("Sheet1", "A2", &row); err != nil {
		t.Fatal(err)
	}
	path := t.TempDir() + "/customer.xlsx"
	if err := customer.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	rows, exceptions, err := ParseCustomer(t.Context(), path)
	if err != nil || len(exceptions) != 0 || len(rows) != 1 {
		t.Fatalf("%v %+v %+v", err, rows, exceptions)
	}
	if rows[0].URLKey != "https://www.douyin.com/user/abc" || rows[0].Level != "2" || rows[0].LinkedAt != nil || rows[0].AuthDouyin != "授权成功" {
		t.Fatalf("%+v", rows[0])
	}
	if rows[0].SubmitAt == nil || rows[0].SubmitAt.Format(time.RFC3339) == "" {
		t.Fatal("missing submit time")
	}

	supplier := excelize.NewFile()
	defer supplier.Close()
	shead := make([]any, len(supplierHeaders))
	for i, name := range supplierHeaders {
		shead[i] = name
	}
	if err := supplier.SetSheetRow("Sheet1", "A1", &shead); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	dyQueryURL := "https://www.douyin.com/user/MS4wLjABAAAAsxu6kBovUbCyHo1aYXkvoQrM36uiI1ti-wyEPXrOY78oKaXBu8tr5XsZ7G2w-UHN?from_tab_name=main&vid=7676796725859749139"
	dyWantURL := "https://www.douyin.com/user/MS4wLjABAAAAsxu6kBovUbCyHo1aYXkvoQrM36uiI1ti-wyEPXrOY78oKaXBu8tr5XsZ7G2w-UHN"
	srowOK := []any{"张三", "2026-10-01", "夸克名", "qid-1", "美食", "抖音", "黑俊(六郎）", "abc", dyQueryURL, "A", "shot.png"}
	srowEmoji := []any{"张三", "2026-10-01", "夸克名2", "qid-2", "美食", "抖音", "黑俊❤️(六郎）", "abc2", "https://www.douyin.com/user/abc2", "A", "shot.png"}
	if err := supplier.SetSheetRow("Sheet1", "A2", &srowOK); err != nil {
		t.Fatal(err)
	}
	if err := supplier.SetSheetRow("Sheet1", "A3", &srowEmoji); err != nil {
		t.Fatal(err)
	}
	spath := t.TempDir() + "/supplier.xlsx"
	if err := supplier.SaveAs(spath); err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseSupplier(t.Context(), spath, map[string][]byte{"shot.png": buf.Bytes()})
	if err != nil || len(parsed) != 2 {
		t.Fatalf("%v %+v", err, parsed)
	}
	if parsed[0].Reason != "" || parsed[0].ImageType != "image/png" || parsed[0].Homepage != dyWantURL || parsed[0].URLKey != dyWantURL {
		t.Fatalf("clean row failed: %+v", parsed[0])
	}
	if parsed[1].Reason == "" {
		t.Fatalf("emoji nickname row should be rejected: %+v", parsed[1])
	}
}

func TestSignOSSStable(t *testing.T) {
	got := signOSS("PUT", "image/png", "Mon, 02 Jan 2006 15:04:05 GMT", "/bucket/quark/1/2/a.png", "secret")
	if got == "" || len(got) < 20 {
		t.Fatal(got)
	}
	again := signOSS("PUT", "image/png", "Mon, 02 Jan 2006 15:04:05 GMT", "/bucket/quark/1/2/a.png", "secret")
	if got != again {
		t.Fatal("signature changed")
	}
}

func TestLocalStoreRoundTrip(t *testing.T) {
	store := localStore{root: t.TempDir()}
	body := []byte{0xff, 0xd8, 0xff, 1}
	if err := store.Put(t.Context(), "quark/1/2/a.jpg", body, "image/jpeg"); err != nil {
		t.Fatal(err)
	}
	got, kind, err := store.Get(t.Context(), "quark/1/2/a.jpg")
	if err != nil || kind != "image/jpeg" || !bytes.Equal(got, body) {
		t.Fatalf("%v %s %x", err, kind, got)
	}
}

func TestSheetBudgetIncludesSparseAndInvalidRows(t *testing.T) {
	f := excelize.NewFile()
	defer f.Close()
	_ = f.SetSheetRow("Sheet1", "A1", &[]string{"昵称", "链接"})
	_ = f.SetCellValue("Sheet1", "A3", "bad")
	_, _ = f.NewSheet("second")
	_ = f.SetSheetRow("second", "A1", &[]string{"昵称", "链接"})
	_ = f.SetCellValue("second", "A2", "next")
	n := 2
	var rowNos []int
	visit := func(row int, _ []string) { rowNos = append(rowNos, row) }
	if err := scanSheet(t.Context(), f, "Sheet1", &n, visit, importtemplate.Defaults(importtemplate.HighValue)); err != nil {
		t.Fatal(err)
	}
	if n != 0 || len(rowNos) != 1 || rowNos[0] != 3 {
		t.Fatalf("budget %d and physical rows %v", n, rowNos)
	}
	if err := scanSheet(t.Context(), f, "second", &n, visit, importtemplate.Defaults(importtemplate.HighValue)); err == nil {
		t.Fatal("per-workbook limit did not reject next sheet")
	}
}

func TestWorkbookAdmissionReturnsRetryableStatus(t *testing.T) {
	for i := 0; i < cap(writeSlots); i++ {
		if !beginWrite(httptest.NewRecorder()) {
			t.Fatal("available slot rejected")
		}
		defer func() { <-writeSlots }()
	}
	r := httptest.NewRecorder()
	if beginWrite(r) || r.Code != 429 || r.Header().Get("Retry-After") == "" {
		t.Fatal("missing retry response")
	}
}
