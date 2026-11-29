package migrate

import (
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestRetireSampleMaterialsUpgradeProtectsAvatarEditsAndTasks(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "samples.db")
	dataDir := filepath.Join(root, "src/shared/data")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// 旧安装目录可能仍有此文件，启动和再次打开都不应从它恢复数据。
	if err := os.WriteFile(filepath.Join(dataDir, "promptAssets.json"), []byte(`{"data":{"personas":[{"id":"old-sample","name":"样例","description":"旧安装样例"}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	items := mustMigrations()
	index := slices.IndexFunc(items, func(item migration) bool { return item.version == "20261129_02_retire_sample_materials" })
	if index < 0 {
		t.Fatal("缺少素材清退迁移")
	}
	if err := applyPending(t.Context(), db, items[:index]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		UPDATE AvatarVoice SET workspaceId='local';
		UPDATE AvatarVoice SET promptText='我的配音文案' WHERE id='voice_preset_01';
		UPDATE AvatarCharacter SET workspaceId='another-workspace' WHERE id='avatar_preset_05';
		UPDATE AvatarFont SET previewUrl='/custom-preview.jpg' WHERE id='font_feibo';
		INSERT INTO AvatarVideoTask(id,workspaceId,title,scriptContent,avatarId,voiceId,fontId)
		VALUES ('created-video','me','已保存成片','原稿','avatar_preset_02','preset_voice_02','font_ali_yuanti');
		INSERT INTO canvas_drafts VALUES ('me','draft',1,'{"selectedVoice":"voice_preset_03","avatar":"preset_human_03"}','[]',1,1);
		INSERT INTO PersonaAsset(id,workspaceId,name,description,updatedAt) VALUES ('mine','me','我的人物','保留','now');
	`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := Run(dbPath, root, true); err != nil {
			t.Fatal(err)
		}
	}
	assertMaterialIDs(t, db, "AvatarVoice", "voice_preset_01,voice_preset_02,voice_preset_03")
	assertMaterialIDs(t, db, "AvatarCharacter", "avatar_preset_02,avatar_preset_03,avatar_preset_05")
	assertMaterialIDs(t, db, "AvatarFont", "font_ali_yuanti,font_feibo")
	assertMaterialIDs(t, db, "AvatarVideoTask", "created-video")
	assertMaterialIDs(t, db, "PersonaAsset", "mine")
}

func TestRetireSampleMaterialsOnlyRemovesUnmodifiedUnreferencedOfficialRows(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "materials.db")
	if err := Run(dbPath, "", false); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`
		INSERT INTO PromptAlbum(id,workspaceId,name,sourceKey) VALUES ('linked-album','official','旧图集','original');
		INSERT INTO SceneAsset(id,workspaceId,title,description,lighting,updatedAt)
		VALUES ('linked-scene','official','样例场景','','','now'),('unused-scene','official','样例场景','','','now');
		INSERT INTO ActionAsset(id,workspaceId,title,action,shotType,sceneId,updatedAt)
		VALUES ('custom-action','me','我的动作','','','linked-scene','now');
		INSERT INTO PersonaAsset(id,workspaceId,name,description,albumId,updatedAt) VALUES
			('old','official','样例','原始内容',NULL,'now'),
			('uploaded','me','样例','原始内容','linked-album','now'),
			('edited','official','样例','用户已编辑',NULL,'now'),
			('saved','official','样例','原始内容',NULL,'now'),
			('other-official','official','样例','原始内容',NULL,'now');
		INSERT INTO canvas_drafts VALUES ('me','draft',1,'{"nodes":[{"settings":{"personaId":"saved"}}]}','[]',1,1);
	`); err != nil {
		t.Fatal(err)
	}
	personaHashes := map[string]string{}
	for _, id := range []string{"old", "uploaded", "edited", "saved"} {
		personaHashes[id] = sha256Hex(`["样例","原始内容"]`)
	}
	groups := []retiredMaterialGroup{
		{Table: "SceneAsset", Columns: []string{"title"}, Hashes: map[string]string{
			"linked-scene": sha256Hex(`["样例场景"]`), "unused-scene": sha256Hex(`["样例场景"]`),
		}},
		{Table: "PersonaAsset", Columns: []string{"name", "description"}, Hashes: personaHashes},
		{Table: "PromptAlbum", Columns: []string{"name"}, Hashes: map[string]string{"linked-album": sha256Hex(`["旧图集"]`)}},
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := removeUnchangedMaterials(t.Context(), tx, groups); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	assertMaterialIDs(t, db, "SceneAsset", "linked-scene")
	assertMaterialIDs(t, db, "ActionAsset", "custom-action")
	assertMaterialIDs(t, db, "PersonaAsset", "edited,other-official,saved,uploaded")
	assertMaterialIDs(t, db, "PromptAlbum", "linked-album")
	assertMaterialIDs(t, db, "AssetProductCategory", "jewelry")
}

func assertMaterialIDs(t *testing.T, db *sql.DB, table, want string) {
	t.Helper()
	var ids string
	err := db.QueryRowContext(t.Context(), `SELECT COALESCE(group_concat(id), '') FROM (SELECT id FROM `+ident(table)+` ORDER BY id)`).Scan(&ids)
	if err != nil || ids != want {
		t.Errorf("%s 保留 ID %v，期望 %s，错误 %v", table, ids, want, err)
	}
}
