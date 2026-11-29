package aigateway

import (
	"database/sql"
	"net/url"
	"path/filepath"
	"slices"
	"testing"
)

func TestWorkbenchChannelSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "旧库 #1 ?.db")
	if got, err := readWorkbenchChannels(path); err != nil || len(got) != 0 {
		t.Fatalf("不存在的可选来源：%v", err)
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE RelayChannel(id TEXT, name TEXT,protocol TEXT,baseUrl TEXT,apiKeysEncrypted TEXT,priority INTEGER,status TEXT);
		INSERT INTO RelayChannel VALUES ('ch1','样例','openai','https://test.invalid',NULL,7,'enabled')`); err != nil {
		t.Fatal(err)
	}
	got, err := readWorkbenchChannels(path)
	if err != nil || len(got) != 1 || got[0].name != "样例" || got[0].priority != 7 || len(got[0].models) != 0 {
		t.Fatalf("兼容未设模型绑定的渠道：%v", err)
	}
	if _, err := db.Exec(`CREATE TABLE ChannelModelBinding(channelId TEXT,canonicalModelId TEXT,enabled INTEGER);
		INSERT INTO ChannelModelBinding VALUES ('ch1','enabled-model',1),('ch1','disabled-model',0)`); err != nil {
		t.Fatal(err)
	}
	got, err = readWorkbenchChannels(path)
	if err != nil || len(got) != 1 || !slices.Equal(got[0].models, []string{"enabled-model"}) {
		t.Fatalf("模型绑定未正确加载：%v", err)
	}
	if _, err := db.Exec(`DROP TABLE RelayChannel`); err != nil {
		t.Fatal(err)
	}
	if _, err := readWorkbenchChannels(path); err == nil {
		t.Fatal("已存在但缺少渠道表的来源必须报告错误")
	}
}
