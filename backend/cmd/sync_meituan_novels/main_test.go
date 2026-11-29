package main

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

func TestExportPreservesSourceAndWritesPrivateArchive(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "fixture.db")
	st, err := store.New(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveBook(model.Book{BookID: "fixture-1", BookName: "测试书目"}); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "books.json.gz")
	if err := runExport(source, out); err != nil {
		t.Fatal(err)
	}
	if err := runExport(source, source); err == nil {
		t.Fatal("应拒绝覆盖源库")
	}
	after, err := os.ReadFile(source)
	if err != nil || sha256.Sum256(before) != sha256.Sum256(after) {
		t.Fatal("源库已变更")
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("包文件权限错误")
	}
	r, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var snap novelSnapshot
	if err := json.NewDecoder(r).Decode(&snap); err != nil {
		t.Fatal(err)
	}
	for _, b := range snap.Books {
		if b.Book.BookID == "fixture-1" {
			return
		}
	}
	t.Fatal("导出包缺少源书目")
}
