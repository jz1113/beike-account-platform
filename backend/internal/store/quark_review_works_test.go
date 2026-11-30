package store

import (
	"encoding/json"
	"slices"
	"testing"

	"meituan-novel-backend/internal/model"
)

func TestQuarkReviewQueueWorks(t *testing.T) {
	st := openTempTestStore(t)
	orgID, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "作品数回归机构", Kind: "SUPPLIER", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	row := []string{
		"2026-11-27", "测试达人", "ReviewWorks01",
		"https://www.xiaohongshu.com/user/profile/reviewworks01?from=share",
		"5万", "75", "兴趣爱好", "提报员",
	}
	batch, err := st.SubmitSingleQuarkAccount(orgID, 0, 1, "提报员", row)
	if err != nil || batch.Accepted != 1 {
		t.Fatalf("创建待审提报失败：批次 %+v，错误 %v", batch, err)
	}

	checkQueue := func(t *testing.T, want string) {
		t.Helper()
		items, total, err := st.ListQuarkAccounts(QuarkAccountFilter{OrgID: orgID, ReviewFilter: "pending"})
		if err != nil || total != 1 || len(items) != 1 {
			t.Fatalf("读取待审队列失败：总数 %d，条数 %d，错误 %v", total, len(items), err)
		}
		if items[0].Works != want {
			t.Errorf("待审作品数为 %q，期望 %q", items[0].Works, want)
		}
	}
	// 正常提报通过审核列表读回。
	checkQueue(t, "75")

	zero := slices.Clone(row)
	zero[5] = "0"
	invalid := slices.Clone(row)
	invalid[5] = "待补充"
	other := slices.Clone(row)
	other[2] = "另一个账号"
	swapped := slices.Clone(row)
	swapped[0], swapped[5] = "75", "20261127"
	customerRow := []string{"12", "小红书", "", row[1], row[3], "96", row[2], "A", "50000", "84", "审核通过", "", "", "", "", ""}
	for _, tc := range []struct {
		name, accountWorks, sourceWorks string
		raw                             []string
		want                            string
	}{
		{"迁移账号有原始作品数", "", "", row, "75"},
		{"零作品数", "", "", zero, "0"},
		{"账号已存值优先", "80", "70", row, "80"},
		{"来源已存值优先于原表", "", "70", row, "70"},
		{"来源没有原始数据", "", "", []string{}, ""},
		{"原表未填数字", "", "", invalid, ""},
		{"原始行属于另一个账号", "", "", other, ""},
		{"自定义模板调换作品数和日期", "", "", swapped, ""},
		{"客户评级格式不能误读为提报", "", "", customerRow, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.raw)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = st.db.Exec("UPDATE quark_accounts SET works = ? WHERE batch_id = ?", tc.accountWorks, batch.ID); err != nil {
				t.Fatal(err)
			}
			if _, err = st.db.Exec("UPDATE quark_source_rows SET works = ?, raw_json = ? WHERE batch_id = ?", tc.sourceWorks, string(raw), batch.ID); err != nil {
				t.Fatal(err)
			}
			checkQueue(t, tc.want)
		})
	}
}

func TestQuarkReviewOptionalWorksWithCustomColumn(t *testing.T) {
	st := openTempTestStore(t)
	orgID, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "自定义提报表机构", Kind: "SUPPLIER", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveQuarkSettings(model.QuarkAdmissionSettings{}); err != nil {
		t.Fatal(err)
	}
	spec, err := lookupTemplateSpec("SUPPLIER")
	if err != nil {
		t.Fatal(err)
	}
	cols := defaultTemplateColumns(spec)
	cols[5] = model.ImportTemplateColumn{Header: "广告数"}
	if _, err := st.PublishImportTemplate("SUPPLIER", cols, nil); err != nil {
		t.Fatal(err)
	}
	var headers []string
	for _, col := range cols {
		headers = append(headers, col.Header)
	}
	data := [][]string{headers, {"11.27", "自定义达人", "account1", "https://www.douyin.com/user/account1", "50000", "75", "美食", "提报员"}}
	batch, err := st.ImportAccountsWorkbook(orgID, 0, 1, "提报员", "SUPPLIER", "自定义提报.xlsx", "custom-optional", data, nil)
	if err != nil || batch.Accepted != 1 {
		t.Fatalf("导入自定义提报表失败：批次 %+v，错误 %v", batch, err)
	}
	items, _, err := st.ListQuarkAccounts(QuarkAccountFilter{OrgID: orgID, ReviewFilter: "pending"})
	if err != nil || len(items) != 1 {
		t.Fatalf("读取待审账号失败：条数 %d，错误 %v", len(items), err)
	}
	if items[0].Works != "" {
		t.Fatalf("自定义表省略作品数，实际误读为 %q", items[0].Works)
	}
}
