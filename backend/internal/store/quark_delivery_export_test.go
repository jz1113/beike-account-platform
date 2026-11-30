package store

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestQuarkDeliveryWorkbookPlatform(t *testing.T) {
	st := openTempTestStore(t)
	const uid = "3546721590184256"
	input := [][]string{
		{"B站", "B站", uid, "https://space.bilibili.com/" + uid},
		{"小红书", "小红书达人", "01234", "https://www.xiaohongshu.com/user/profile/test"},
	}
	for i, r := range input {
		_, err := st.db.Exec(`INSERT INTO quark_accounts
			(source_row_id, platform, nickname, account_id, homepage, url_key, review_state, created_at)
			VALUES (?, ?, ?, ?, ?, ?, 'APPROVED', 1)`, i+1, r[0], r[1], r[2], r[3], r[3])
		if err != nil {
			t.Fatal(err)
		}
	}
	batch, err := st.CreateDeliveryExport(1, "审核员", "交付测试", "", true)
	if err != nil || batch.Accepted != len(input) {
		t.Fatalf("创建交付批次失败：%+v，%v", batch, err)
	}
	checkWorkbook := func(data []byte) *excelize.File {
		t.Helper()
		f, err := excelize.OpenReader(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		rows, err := f.GetRows(f.GetSheetName(0))
		want := [][]string{
			{"平台", "账号昵称", "账号id", "主页链接"},
			{"哔哩哔哩", input[0][1], uid, input[0][3]},
			input[1],
		}
		if err != nil || !reflect.DeepEqual(rows, want) {
			t.Fatalf("交付表内容错误：%v，%v", rows, err)
		}
		return f
	}
	var stored []byte
	if err := st.db.QueryRow(`SELECT content FROM quark_exports WHERE id = ?`, batch.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	f := checkWorkbook(stored)
	download, err := st.GetQuarkExportBytes(batch.ID)
	if err != nil || !bytes.Equal(stored, download) {
		t.Fatalf("新格式交付表应直接返回归档内容：%v", err)
	}

	// 模拟已归档的旧格式交付表，校验同一批次重新下载时的平台列。
	if err := f.SetCellStr(f.GetSheetName(0), "A2", "B站"); err != nil {
		t.Fatal(err)
	}
	legacy, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`UPDATE quark_exports SET content = ? WHERE id = ?`, legacy.Bytes(), batch.ID); err != nil {
		t.Fatal(err)
	}
	download, err = st.GetQuarkExportBytes(batch.ID)
	if err != nil {
		t.Fatal(err)
	}
	checkWorkbook(download)
}
