package library

import (
	"beike.local/cloud/src/backend/internal/platform/database"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

func actionMediaValues(data map[string]any) (string, string, string, error) {
	kind, err := textOrDefault(data["mediaType"], "image")
	if err != nil {
		return "", "", "", err
	}
	if kind != "image" && kind != "video" && kind != "depth-image" && kind != "depth-video" {
		return "", "", "", LibraryUpdateError{Message: "动作媒体类型无效"}
	}
	media, err := textOrDefault(data["mediaUrl"], "")
	if err != nil {
		return "", "", "", err
	}
	source, err := textOrDefault(data["sourceUrl"], "")
	if err != nil {
		return "", "", "", err
	}
	if kind != "image" && strings.TrimSpace(media) == "" {
		return "", "", "", LibraryUpdateError{Message: "请上传动作图片或视频"}
	}
	return kind, media, source, nil
}

func appearanceAudience(fields map[string]any, outfit bool) string {
	if audience, ok := explicitAudience(fields["dimensions"]); ok {
		if audienceAllowed(outfit, audience) {
			return audience
		}
		return "unknown"
	}
	text := appearanceText(fields)
	age := appearanceAge(text)
	gender := appearanceGender(text, outfit)
	candidate := age + "_" + gender
	if age != "" && audienceAllowed(outfit, candidate) {
		return candidate
	}
	return "unknown"
}

func explicitAudience(value any) (string, bool) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", false
	}
	var parsed map[string]any
	if json.Unmarshal([]byte(text), &parsed) != nil {
		return "", false
	}
	audience, ok := parsed["audience"].(string)
	return audience, ok
}

func appearanceText(fields map[string]any) string {
	parts := []string{}
	for _, key := range []string{"name", "title", "description", "reversePrompt", "top", "bottom", "tags", "dimensions"} {
		if text := libraryText(fields[key]); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "；")
}

func appearanceGender(value string, outfit bool) string {
	text := strings.ToLower(negativeAppearancePattern.ReplaceAllString(value, ""))
	male := maleAppearancePattern.MatchString(text)
	female := femaleAppearancePattern.MatchString(text)
	dress := outfit && dressAppearancePattern.MatchString(text)
	if outfit && unisexAppearancePattern.MatchString(text) && !dress && !male && !female {
		return "unisex"
	}
	if outfit && (female || dress) {
		return "female"
	}
	if male && (female || dress) {
		return "unknown"
	}
	if male {
		return "male"
	}
	if female || dress {
		return "female"
	}
	return "unknown"
}

func appearanceAge(text string) string {
	groups := map[string]struct{}{}
	for _, match := range ageNumberPattern.FindAllStringSubmatch(text, -1) {
		var age int
		for _, digit := range match[1] {
			age = age*10 + int(digit-'0')
		}
		switch {
		case age < 18:
			groups["child"] = struct{}{}
		case age >= 60:
			groups["senior"] = struct{}{}
		default:
			groups["adult"] = struct{}{}
		}
	}
	if childAppearancePattern.MatchString(text) {
		groups["child"] = struct{}{}
	}
	if seniorAppearancePattern.MatchString(text) {
		groups["senior"] = struct{}{}
	}
	if adultAppearancePattern.MatchString(text) {
		groups["adult"] = struct{}{}
	}
	if len(groups) == 0 && labeledAdultPattern.MatchString(text) {
		groups["adult"] = struct{}{}
	}
	if len(groups) != 1 {
		return ""
	}
	for age := range groups {
		return age
	}
	return ""
}

func audienceAllowed(outfit bool, name string) bool {
	switch name {
	case "adult_male", "adult_female", "senior_male", "senior_female", "child_male", "child_female", "unknown":
		return true
	case "adult_unisex", "senior_unisex", "child_unisex":
		return outfit
	default:
		return false
	}
}

type columnKind int

const (
	colText columnKind = iota
	colNullText
	colInt
	colNullInt
	colBool
	colNullFloat
)

type assetColumn struct {
	name string
	kind columnKind
}

type rowQuery interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func loadLibraryItem(ctx context.Context, q rowQuery, table string, columns []assetColumn, id, workspace string) (json.RawMessage, error) {
	return loadScopedLibraryItem(ctx, q, table, columns, id, `"workspaceId" = ?`, []any{id, workspace})
}

func loadSharedLibraryItem(ctx context.Context, q rowQuery, table string, columns []assetColumn, id, workspace string) (json.RawMessage, error) {
	return loadScopedLibraryItem(ctx, q, table, columns, id, `"workspaceId" IN (?, ?)`, []any{id, workspace, database.OfficialWorkspace})
}

func loadScopedLibraryItem(ctx context.Context, q rowQuery, table string, columns []assetColumn, id, where string, args []any) (json.RawMessage, error) {
	names := make([]string, len(columns))
	holders := make([]any, len(columns))
	for i, column := range columns {
		names[i] = `"` + column.name + `"`
		switch column.kind {
		case colInt, colNullInt, colBool:
			holders[i] = new(sql.NullInt64)
		default:
			holders[i] = new(sql.NullString)
		}
	}
	query := `SELECT ` + strings.Join(names, ", ") + ` FROM "` + table + `" WHERE "id" = ? AND ` + where
	if err := q.QueryRowContext(ctx, query, args...).Scan(holders...); err != nil {
		return nil, err
	}
	fields := make([]any, 0, len(columns)*2)
	for i, column := range columns {
		fields = append(fields, column.name, columnJSON(column.kind, holders[i]))
	}
	return orderedJSON(fields)
}

func columnJSON(kind columnKind, holder any) any {
	switch kind {
	case colBool:
		value := holder.(*sql.NullInt64)
		if !value.Valid {
			return nil
		}
		return value.Int64 != 0
	case colInt, colNullInt:
		value := holder.(*sql.NullInt64)
		if !value.Valid {
			return nil
		}
		return value.Int64
	default:
		value := holder.(*sql.NullString)
		if !value.Valid {
			return nil
		}
		return value.String
	}
}

func orderedJSON(fields []any) (json.RawMessage, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i := 0; i < len(fields); i += 2 {
		if i > 0 {
			buf.WriteByte(',')
		}
		key, err := json.Marshal(fields[i])
		if err != nil {
			return nil, err
		}
		var value bytes.Buffer
		encoder := json.NewEncoder(&value)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(fields[i+1]); err != nil {
			return nil, err
		}
		buf.Write(key)
		buf.WriteByte(':')
		buf.Write(bytes.TrimRight(value.Bytes(), "\n"))
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func textColumn(name string) assetColumn { return assetColumn{name, colText} }
func nullColumn(name string) assetColumn { return assetColumn{name, colNullText} }
func intColumn(name string) assetColumn  { return assetColumn{name, colInt} }
func nullIntColumn(name string) assetColumn {
	return assetColumn{name, colNullInt}
}
func boolColumn(name string) assetColumn { return assetColumn{name, colBool} }

type styleMatch struct {
	field string
	text  string
	exact bool
}

func styleCategoryMatches(assetType, category string) []styleMatch {
	lookup := category
	if assetType == "action" {
		lookup = strings.TrimSpace(category)
	}
	if assetType == "scene_bundle" {
		assetType = "scene"
	}
	if matches, ok := styleCategoryTable(assetType)[lookup]; ok {
		return matches
	}
	return defaultStyleMatches(assetType, lookup)
}

func styleCategoryTable(assetType string) map[string][]styleMatch {
	switch assetType {
	case "scene":
		return sceneStyleMatches
	case "outfit":
		return outfitStyleMatches
	case "action":
		return actionStyleMatches
	case "persona":
		return personaStyleMatches
	default:
		return nil
	}
}

func defaultStyleMatches(assetType, category string) []styleMatch {
	switch assetType {
	case "scene":
		return append([]styleMatch{exactStyle("category", category)}, containsStyle([]string{"tags", "title", "description", "reversePrompt"}, category)...)
	case "outfit":
		return append([]styleMatch{exactStyle("category", category)}, containsStyle([]string{"tags", "title", "top", "bottom", "reversePrompt"}, category)...)
	case "action":
		return []styleMatch{exactStyle("shotType", category), exactStyle("category", category), {field: "tags", text: category}}
	case "persona":
		return append([]styleMatch{exactStyle("category", category)}, containsStyle([]string{"tags", "name", "description", "reversePrompt"}, category)...)
	case "full_prompt":
		return append([]styleMatch{exactStyle("category", category)}, containsStyle([]string{"albumName", "tags", "title", "reversePromptZh"}, category)...)
	default:
		return append([]styleMatch{exactStyle("category", category)}, containsStyle([]string{"tags", "title"}, category)...)
	}
}

func exactStyle(field, text string) styleMatch {
	return styleMatch{field: field, text: text, exact: true}
}

func containsStyle(fields []string, text string) []styleMatch {
	matches := make([]styleMatch, 0, len(fields))
	for _, field := range fields {
		matches = append(matches, styleMatch{field: field, text: text})
	}
	return matches
}

func textMatches(field string, words ...string) []styleMatch {
	matches := make([]styleMatch, 0, len(words))
	for _, word := range words {
		matches = append(matches, styleMatch{field: field, text: word})
	}
	return matches
}

func styleColumn(field string) bool {
	switch field {
	case "category", "title", "description", "tags", "reversePrompt", "top", "bottom", "name", "suitableAnatomy", "action", "shotType", "albumName", "reversePromptZh", "reversePromptEn", "sceneSummary", "outfitSummary", "actionSummary":
		return true
	default:
		return false
	}
}
