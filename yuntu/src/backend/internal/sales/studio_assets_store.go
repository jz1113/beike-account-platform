package sales

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"beike.local/cloud/src/backend/internal/sales/domain"
)

func queryStudioPersonas(ctx context.Context, db *sql.DB, workspace string) ([]studioPersona, error) {
	out := []studioPersona{}
	seen := map[string]bool{}
	scanRow := func(id, name, desc, tags, avatar, sources, dims string) {
		if strings.TrimSpace(name) == "" || seen[id] {
			return
		}
		seen[id] = true
		imgs := parseSourceImageList(sources, avatar)
		face := strings.TrimSpace(avatar)
		if face == "" && len(imgs) > 0 {
			face = imgs[0]
		}
		fullBody := face
		for _, candidate := range imgs {
			if candidate != face {
				fullBody = candidate
				break
			}
		}
		if fullBody == "" && len(imgs) > 0 {
			fullBody = imgs[0]
		}
		face, fullBody, voice := studioPersonaAnchors(dims, imgs, face, fullBody)
		out = append(out, studioPersona{
			DefaultVoiceID: voice,
			ID:             id, Name: name, Description: desc, Tags: tags, Dimensions: strings.TrimSpace(dims),
			IdentityURL: studioPersonaIdentityURL(dims, imgs, avatar),
			AvatarURL:   face, FullBodyURL: fullBody, FaceURL: face, SourceImages: imgs,
			HasReferenceImage: len(imgs) > 0, Source: "persona_library",
		})
	}
	rows, err := db.QueryContext(ctx, `SELECT "id","name","description","tags",COALESCE("avatarUrl",''),COALESCE("sourceImages",''),COALESCE("dimensions",'') FROM "PersonaAsset" WHERE "workspaceId" = ? ORDER BY "isFavorite" DESC,"usageCount" DESC,"createdAt" DESC`, workspace)
	legacy := false
	if err != nil {
		rows, err = db.QueryContext(ctx, `SELECT "id","name","description","tags",COALESCE("avatarUrl",''),COALESCE("sourceImages",'') FROM "PersonaAsset" WHERE "workspaceId" = ? ORDER BY "isFavorite" DESC,"usageCount" DESC,"createdAt" DESC`, workspace)
		legacy = true
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, name, desc, tags, avatar, sources, dims string
		values := []any{&id, &name, &desc, &tags, &avatar, &sources}
		if !legacy {
			values = append(values, &dims)
		}
		if err := rows.Scan(values...); err != nil {
			return nil, err
		}
		scanRow(id, name, desc, tags, avatar, sources, dims)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	avatars, err := db.QueryContext(ctx, `SELECT "id","name","description",COALESCE("coverUrl",'') FROM "AvatarCharacter" WHERE "workspaceId" = ? AND "status"=1 ORDER BY "createdAt" DESC`, workspace)
	if err != nil {
		return nil, err
	}
	defer avatars.Close()
	for avatars.Next() {
		var id, name, desc, cover string
		if err := avatars.Scan(&id, &name, &desc, &cover); err != nil {
			return nil, err
		}
		if strings.TrimSpace(name) == "" || seen[id] {
			continue
		}
		seen[id] = true
		trimmedCover := strings.TrimSpace(cover)
		imgs := []string{}
		if trimmedCover != "" {
			imgs = []string{trimmedCover}
		}
		out = append(out, studioPersona{
			ID: id, Name: name, Description: desc, Tags: "数字人主播",
			IdentityURL: trimmedCover,
			AvatarURL:   trimmedCover, FullBodyURL: trimmedCover, FaceURL: trimmedCover, SourceImages: imgs,
			HasReferenceImage: trimmedCover != "", Source: "avatar_preset",
		})
	}
	return out, avatars.Err()
}

func queryStudioScenes(ctx context.Context, db *sql.DB, workspace string) ([]studioScene, error) {
	out := []studioScene{}
	seen := map[string]bool{}
	rows, err := db.QueryContext(ctx, `SELECT "id","title","description","lighting","category","spatialType",COALESCE("tags",''),COALESCE("suitableCategories",'[]'),COALESCE("coverUrl",''),COALESCE("sourceImages",''),COALESCE("dimensions",'') FROM "SceneAsset" WHERE "workspaceId" = ? ORDER BY "isFavorite" DESC,"usageCount" DESC,"createdAt" DESC`, workspace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item studioScene
		var rawCats, rawSources string
		if err := rows.Scan(&item.ID, &item.Title, &item.Description, &item.Lighting, &item.Category, &item.SpatialType, &item.Tags, &rawCats, &item.CoverURL, &rawSources, &item.Dimensions); err != nil {
			return nil, err
		}
		if strings.TrimSpace(item.Title) == "" || seen[item.ID] {
			continue
		}
		seen[item.ID] = true
		_ = json.Unmarshal([]byte(rawCats), &item.SuitableCategories)
		if item.SuitableCategories == nil {
			item.SuitableCategories = []string{}
		}
		item.SourceImages = parseSourceImageList(rawSources, item.CoverURL)
		if item.CoverURL == "" && len(item.SourceImages) > 0 {
			item.CoverURL = item.SourceImages[0]
		}
		item.Source = "scene_library"
		out = append(out, item)
	}
	return out, rows.Err()
}

func queryStudioVoices(ctx context.Context, db *sql.DB, workspace string) ([]studioVoice, error) {
	out := []studioVoice{}
	rows, err := db.QueryContext(ctx, `SELECT "id","name","voiceId","gender",COALESCE("tags",'[]'),COALESCE("sampleAudioUrl",''),COALESCE("promptText",'') FROM "AvatarVoice" WHERE "workspaceId" = ? AND "status"=1 ORDER BY "createdAt" DESC`, workspace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item studioVoice
		var rawTags string
		if err := rows.Scan(&item.ID, &item.Name, &item.VoiceID, &item.Gender, &rawTags, &item.SampleAudioURL, &item.PromptText); err != nil {
			return nil, err
		}
		if strings.TrimSpace(item.Name) != "" {
			_ = json.Unmarshal([]byte(rawTags), &item.Tags)
			if item.Tags == nil {
				item.Tags = []string{}
			}
			item.VoiceGroup = normalizeVoiceGroup(item.Gender, "", item.Tags, item.Name, item.PromptText)
			item.TtsVoice = resolveStudioTtsVoice(item.VoiceID, item.SampleAudioURL, item.Gender, item.Tags)
			item.Source = "voice_library"
			out = append(out, item)
		}
	}
	return out, rows.Err()
}

func queryStudioActions(ctx context.Context, db *sql.DB, workspace string) ([]studioAction, error) {
	out := []studioAction{}
	withExtras := true
	rows, err := db.QueryContext(ctx, `SELECT "id","title","action","shotType",COALESCE("camera",''),COALESCE("tags",''),COALESCE("coverUrl",''),COALESCE("mediaType",'image'),COALESCE("mediaUrl",''),COALESCE("sourceUrl",''),COALESCE("sourceImages",'[]'),COALESCE("dimensions",''),COALESCE("productCategoryIds",'[]') FROM "ActionAsset" WHERE "workspaceId" = ? ORDER BY "isFavorite" DESC,"usageCount" DESC,"createdAt" DESC`, workspace)
	if err != nil && strings.Contains(err.Error(), "no such column") {
		withExtras = false
		rows, err = db.QueryContext(ctx, `SELECT "id","title","action","shotType",COALESCE("camera",''),COALESCE("tags",''),COALESCE("coverUrl",''),COALESCE("mediaType",'image'),COALESCE("mediaUrl",''),COALESCE("sourceUrl",''),COALESCE("productCategoryIds",'[]') FROM "ActionAsset" WHERE "workspaceId" = ? ORDER BY "isFavorite" DESC,"usageCount" DESC,"createdAt" DESC`, workspace)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item studioAction
		var rawSources, rawCats string
		var scanErr error
		if withExtras {
			scanErr = rows.Scan(&item.ID, &item.Title, &item.Action, &item.ShotType, &item.Camera, &item.Tags, &item.CoverURL, &item.MediaType, &item.MediaURL, &item.SourceURL, &rawSources, &item.Dimensions, &rawCats)
		} else {
			scanErr = rows.Scan(&item.ID, &item.Title, &item.Action, &item.ShotType, &item.Camera, &item.Tags, &item.CoverURL, &item.MediaType, &item.MediaURL, &item.SourceURL, &rawCats)
		}
		if scanErr != nil {
			return nil, scanErr
		}
		item.SourceImages = parseActionSourceImages(rawSources)
		item.ProductCategoryIDs, item.CategoryID = domain.ParseActionCategoryIDs(rawCats)
		out = append(out, item)
	}
	return out, rows.Err()
}

// Return the complete catalog or an error. A partial catalog would make the
// client mistake temporarily unreadable assets for deleted selections.
func (s salesStore) readStudioAssets(ctx context.Context, workspace string) (map[string]any, error) {
	personas, err := queryStudioPersonas(ctx, s.db, workspace)
	if err != nil {
		return nil, err
	}
	scenes, err := queryStudioScenes(ctx, s.db, workspace)
	if err != nil {
		return nil, err
	}
	actions, err := queryStudioActions(ctx, s.db, workspace)
	if err != nil {
		return nil, err
	}
	voices, err := queryStudioVoices(ctx, s.db, workspace)
	if err != nil {
		return nil, err
	}
	bgms, err := s.queryStudioBgms(ctx, workspace)
	if err != nil {
		return nil, err
	}
	return map[string]any{"success": true, "personas": personas, "scenes": scenes, "actions": actions, "voices": voices, "bgms": bgms}, nil
}

// Keep the original identity source separate from generated face/front views.
// A stale explicit main must not silently become a derived image or images[0].
