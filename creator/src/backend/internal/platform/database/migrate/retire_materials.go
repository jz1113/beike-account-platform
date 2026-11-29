package migrate

import (
	"context"
	"encoding/json"
	"strings"
)

// 指纹取自旧版空库初始化后的记录。清单保存原始 ID、字段顺序，
// 以及 SQLite json_array 按该顺序序列化字段后计算的 SHA-256。
type retiredMaterialGroup struct {
	Table   string            `json:"table"`
	Columns []string          `json:"columns"`
	Hashes  map[string]string `json:"hashes"`
}

func retireSampleMaterials(ctx context.Context, db execer) error {
	var groups []retiredMaterialGroup
	if err := json.Unmarshal([]byte(sourceText("retired_material_fingerprints.json")), &groups); err != nil {
		return err
	}
	return removeUnchangedMaterials(ctx, db, groups)
}

func removeUnchangedMaterials(ctx context.Context, db execer, groups []retiredMaterialGroup) error {
	if err := exec(ctx, db, `CREATE TEMP TABLE retiring_materials (id TEXT PRIMARY KEY, source TEXT NOT NULL, externalId TEXT NOT NULL)`); err != nil {
		return err
	}
	for _, group := range groups {
		if err := collectRetiredMaterials(ctx, db, group); err != nil {
			return err
		}
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM retiring_materials`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		if err := protectMaterialReferences(ctx, db); err != nil {
			return err
		}
		// 先删除动作再检查场景，最后检查图集，避免触发关联用户素材的级联操作。
		for _, group := range groups {
			if err := deleteRetiredMaterials(ctx, db, group.Table); err != nil {
				return err
			}
		}
	}
	return exec(ctx, db, `DROP TABLE retiring_materials`)
}

func collectRetiredMaterials(ctx context.Context, db execer, group retiredMaterialGroup) error {
	scope, externalID := `"workspaceId" = 'official'`, `''`
	switch group.Table {
	case "AvatarCharacter":
		scope, externalID = `"workspaceId" IN ('legacy','local')`, `"humanId"`
	case "AvatarVoice":
		scope, externalID = `"workspaceId" IN ('legacy','local')`, `"voiceId"`
	case "AvatarFont":
		scope = "1"
	}
	cols := make([]string, len(group.Columns))
	for i, col := range group.Columns {
		cols[i] = ident(col)
	}
	hashes, err := json.Marshal(group.Hashes)
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, `SELECT id, `+externalID+`, json_array(`+strings.Join(cols, ",")+`)
		FROM `+ident(group.Table)+` WHERE `+scope+` AND id IN (SELECT key FROM json_each(?))`, string(hashes))
	if err != nil {
		return err
	}
	var matches [][2]string
	for rows.Next() {
		var id, external, contents string
		if err := rows.Scan(&id, &external, &contents); err != nil {
			rows.Close()
			return err
		}
		if group.Hashes[id] == sha256Hex(contents) {
			matches = append(matches, [2]string{id, external})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, match := range matches {
		if err := exec(ctx, db, `INSERT INTO retiring_materials VALUES (?,?,?)`, match[0], group.Table, match[1]); err != nil {
			return err
		}
	}
	return nil
}

func protectMaterialReferences(ctx context.Context, db execer) error {
	if err := exec(ctx, db, `CREATE TEMP TABLE material_references (id TEXT PRIMARY KEY)`); err != nil {
		return err
	}
	for _, ref := range [][2]string{
		{"AvatarVideoTask", "avatarId"}, {"AvatarVideoTask", "voiceId"}, {"AvatarVideoTask", "fontId"},
		{"SalesAssetViewJob", "assetId"}, {"FullPromptImageReplacement", "motherAssetId"},
		{"PromptImportSource", "albumId"}, {"CategorySkillObservation", "groupId"},
		{"CategorySkillSampleRole", "groupId"}, {"CategorySkillFeedback", "groupId"},
		{"PromptAssetRegistry", "sourceAssetId"},
	} {
		field := ident(ref[1])
		if err := exec(ctx, db, `INSERT OR IGNORE INTO material_references SELECT `+field+`
			FROM `+ident(ref[0])+` WHERE `+field+` IN (SELECT id FROM retiring_materials UNION SELECT externalId FROM retiring_materials WHERE externalId <> '')`); err != nil {
			return err
		}
	}
	// 从保存的创作内容中只收集已有素材 ID，不修改原作品、媒体地址或任务快照。
	for _, ref := range [][2]string{
		{"canvas_drafts", "graph"}, {"SalesProduct", "draftJson"}, {"SalesProductionPreset", "configJson"},
		{"WorkshopWorkspace", "snapshotJson"}, {"WorkshopBatch", "snapshotJson"},
		{"SalesMediaJob", "retryInput"}, {"SalesAssetViewJob", "assetDataJson"},
	} {
		field := ident(ref[1])
		if err := exec(ctx, db, `INSERT OR IGNORE INTO material_references SELECT j.atom
			FROM `+ident(ref[0])+` AS d, json_tree(CASE WHEN json_valid(d.`+field+`) THEN d.`+field+` ELSE '{}' END) AS j
			WHERE j.type='text' AND j.atom IN (SELECT id FROM retiring_materials UNION SELECT externalId FROM retiring_materials WHERE externalId <> '')`); err != nil {
			return err
		}
	}
	if err := exec(ctx, db, `DELETE FROM retiring_materials WHERE id IN material_references OR externalId IN material_references`); err != nil {
		return err
	}
	return exec(ctx, db, `DROP TABLE material_references`)
}

func deleteRetiredMaterials(ctx context.Context, db execer, table string) error {
	if table == "SceneAsset" {
		if err := exec(ctx, db, `DELETE FROM retiring_materials WHERE source='SceneAsset' AND id IN (SELECT sceneId FROM ActionAsset)`); err != nil {
			return err
		}
	}
	if table == "PromptAlbum" {
		for _, source := range assetTables {
			if err := exec(ctx, db, `DELETE FROM retiring_materials WHERE source='PromptAlbum' AND id IN (SELECT albumId FROM `+ident(source)+`)`); err != nil {
				return err
			}
		}
	}
	if table == "FullPromptAsset" {
		if err := exec(ctx, db, `DELETE FROM FullPromptLibraryNumber WHERE assetId IN (SELECT id FROM retiring_materials WHERE source='FullPromptAsset')`); err != nil {
			return err
		}
	}
	return exec(ctx, db, `DELETE FROM `+ident(table)+` WHERE id IN (SELECT id FROM retiring_materials WHERE source=?)`, table)
}
