package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"meituan-novel-backend/internal/model"
)

func TestAdminSeedPreservesExistingRolesOnRestart(t *testing.T) {
	cfg := Config{DBPath: filepath.Join(t.TempDir(), "seed.db")}
	t.Setenv("ADMIN_INIT_PASSWORD", "fixture-seed-password")
	open := func() *Store {
		t.Helper()
		st, err := NewWithConfig(cfg)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	st := open()
	bootstrap, err := st.GetUserByUsername("金卓")
	if err != nil || bootstrap.Role != "admin" {
		t.Fatalf("新库缺少平台管理员：%v", err)
	}
	if _, err := st.db.Exec("UPDATE users SET username = ? WHERE id = ?", "platform-admin", bootstrap.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st = open()
	if _, err := st.GetUserByUsername("金卓"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("已有平台管理员时不应重复创建账号：%v", err)
	}
	member, err := st.CreateUser(model.User{Username: "金卓", Role: "biz_lead", DeptCode: "ali", ProjectScopes: "quark_account", Status: 1}, "fixture-member-password")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st = open()
	defer st.Close()
	admin, err := st.GetUserByID(bootstrap.ID)
	if err != nil || admin.Role != "admin" {
		t.Fatalf("重启后平台管理员角色发生变化：%v", err)
	}
	reloaded, err := st.GetUserByID(member.ID)
	if err != nil || reloaded.Role != "biz_lead" || !model.OnlyQuarkProject(reloaded.AllowedProjects) || reloaded.YuntuEnabled {
		t.Fatalf("重启后夸克项目成员的身份发生变化：%v", err)
	}
}
