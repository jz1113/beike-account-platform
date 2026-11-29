package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"regexp"
	"strings"
)

func inferCreateSubcategory(data map[string]any) string {
	if value, ok := data["productSubcategory"]; ok {
		text, _ := value.(string)
		return text
	}
	title, _ := data["title"].(string)
	titleKind := digitalKind(title)
	shotKind := shotDigitalKind(data["shotPromptsJson"])
	if titleKind != "" && shotKind != "" && titleKind != shotKind {
		return ""
	}
	if titleKind != "" {
		return titleKind
	}
	return shotKind
}

func digitalKind(text string) string {
	subject := digitalEvidence(text)
	switch {
	case casePattern.MatchString(subject):
		return "case"
	case earphonePattern.MatchString(subject):
		return "earphone"
	case tabletPattern.MatchString(subject):
		return "tablet"
	case isPhoneProduct(subject) || phoneBodyPattern.MatchString(subject):
		return "phone"
	default:
		return ""
	}
}

func digitalEvidence(text string) string {
	subject := giftedAccessoryPattern.ReplaceAllString(text, "")
	subject = negativeAccessoryPattern.ReplaceAllString(subject, "")
	return phoneCameraPattern.ReplaceAllString(subject, "")
}

func isPhoneProduct(title string) bool {
	sold := giftedAccessoryPattern.ReplaceAllString(title, "")
	sold = strings.TrimSpace(sold)
	if accessoryTitlePattern.MatchString(sold) {
		return false
	}
	if phoneTitlePattern.MatchString(sold) {
		return true
	}
	return phoneBrandPattern.MatchString(sold) && phoneScreenPattern.MatchString(sold) && phoneChipPattern.MatchString(sold) && phoneRadioPattern.MatchString(sold)
}

func shotDigitalKind(raw any) string {
	shots := shotTexts(raw)
	if len(shots) == 0 {
		return ""
	}
	if countKind(shots, shotCasePattern) >= 2 {
		return "case"
	}
	if countKind(shots, shotEarphonePattern) >= 2 {
		return "earphone"
	}
	if countKind(shots, shotTabletPattern) >= 2 {
		return "tablet"
	}
	if countKind(shots, shotPhonePattern) >= 2 || phoneSubjectVotes(raw) >= 2 {
		return "phone"
	}
	return ""
}

func shotTexts(raw any) []string {
	var parsed any
	switch typed := raw.(type) {
	case string:
		if json.Unmarshal([]byte(typed), &parsed) != nil {
			return nil
		}
	default:
		parsed = raw
	}
	list, ok := parsed.([]any)
	if !ok {
		return nil
	}
	texts := []string{}
	for _, item := range list {
		object, ok := item.(map[string]any)
		if !ok {
			continue
		}
		title, _ := object["title"].(string)
		prompt, _ := object["prompt"].(string)
		texts = append(texts, digitalEvidence(title+" "+shotSubjectText(prompt)))
	}
	return texts
}

func shotSubjectText(prompt string) string {
	observed := []string{}
	for _, heading := range []string{"主体", "穿搭或物体细节", "物体细节", "动作或摆放"} {
		if section := promptSection(prompt, heading); section != "" {
			observed = append(observed, section)
		}
	}
	if len(observed) > 0 {
		return strings.Join(observed, "；")
	}
	parts := regexp.MustCompile(`【画质与限制】|【负面约束】`).Split(prompt, 2)
	text := parts[0]
	if len([]rune(text)) > 220 {
		return string([]rune(text)[:220])
	}
	return text
}

func promptSection(prompt, heading string) string {
	pattern := regexp.MustCompile(`【` + regexp.QuoteMeta(heading) + `】\s*([\s\S]*?)(?:\n?【[^】]+】|$)`)
	match := pattern.FindStringSubmatch(prompt)
	if len(match) < 2 {
		return ""
	}
	return strings.TrimSpace(match[1])
}

func countKind(texts []string, pattern *regexp.Regexp) int {
	count := 0
	for _, text := range texts {
		if pattern.MatchString(text) {
			count++
		}
	}
	return count
}

func phoneSubjectVotes(raw any) int {
	var parsed any
	switch typed := raw.(type) {
	case string:
		if json.Unmarshal([]byte(typed), &parsed) != nil {
			return 0
		}
	default:
		parsed = raw
	}
	list, ok := parsed.([]any)
	if !ok {
		return 0
	}
	count := 0
	for _, item := range list {
		object, ok := item.(map[string]any)
		if !ok {
			continue
		}
		prompt, _ := object["prompt"].(string)
		if digitalKind(promptSection(prompt, "主体")) == "phone" {
			count++
		}
	}
	return count
}

// InferReferenceSubcategory uses repeated visible subjects, not the chosen folder.
func InferReferenceSubcategory(data map[string]any) string {
	return shotDigitalKind(data["shotPromptsJson"])
}

// ReferenceSubjectSubcategory requires repeated primary-subject evidence. A case
// mentioned only in styling or detail prose is insufficient to reclassify a phone.
func ReferenceSubjectSubcategory(raw any) string {
	var shots []map[string]any
	switch value := raw.(type) {
	case string:
		_ = json.Unmarshal([]byte(value), &shots)
	default:
		body, _ := json.Marshal(value)
		_ = json.Unmarshal(body, &shots)
	}
	votes := map[string]int{}
	for _, shot := range shots {
		prompt, _ := shot["prompt"].(string)
		kind := digitalKind(promptSection(prompt, "主体"))
		if kind != "" {
			votes[kind]++
		}
	}
	for _, kind := range []string{"case", "earphone", "tablet", "phone"} {
		if votes[kind] >= 2 {
			return kind
		}
	}
	return ""
}

func listPromptGroups(ctx context.Context, db *sql.DB, workspace string, page, pageSize int, keyword string, favorite bool, albumID, categoryID string, includeUniversal bool, style string) (LibraryList, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return LibraryList{}, err
	}
	if err := ensureVisiblePromptNumbers(ctx, tx, workspace); err != nil {
		_ = tx.Rollback()
		return LibraryList{}, err
	}
	if err := tx.Commit(); err != nil {
		return LibraryList{}, err
	}
	fields := []string{"title", "albumName", "reversePromptZh", "reversePromptEn", "tags", "sceneSummary", "outfitSummary", "actionSummary"}
	where, args, err := libraryListWhere(ctx, db, workspace, keyword, favorite, albumID, categoryID, includeUniversal, fields, "full_prompt", style)
	if err != nil {
		return LibraryList{}, err
	}
	where = strings.ReplaceAll(where, `"workspaceId"`, `"FullPromptAsset"."workspaceId"`)
	where += " AND " + visiblePromptSQL
	var total int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM "FullPromptAsset" WHERE `+where, args...).Scan(&total); err != nil {
		return LibraryList{}, err
	}
	names := make([]string, len(fullPromptAssetColumns))
	for i, column := range fullPromptAssetColumns {
		names[i] = `"FullPromptAsset"."` + column.name + `"`
	}
	listArgs := append([]any{workspace}, args...)
	listArgs = append(listArgs, pageSize, (page-1)*pageSize)
	rows, err := db.QueryContext(ctx, `
		SELECT `+strings.Join(names, ", ")+` FROM "FullPromptAsset"
		LEFT JOIN "FullPromptLibraryNumber" AS n
			ON n."workspaceId" = ? AND n."assetId" = "FullPromptAsset"."id"
		WHERE `+where+`
		ORDER BY CASE WHEN n."displayNumber" IS NULL THEN 1 ELSE 0 END, n."displayNumber" ASC, "FullPromptAsset"."id" ASC
		LIMIT ? OFFSET ?`, listArgs...)
	if err != nil {
		return LibraryList{}, err
	}
	defer rows.Close()
	items := []json.RawMessage{}
	for rows.Next() {
		item, err := scanLibraryRow(fullPromptAssetColumns, rows)
		if err != nil {
			return LibraryList{}, err
		}
		body, err := decoratePromptListItem(ctx, db, workspace, item)
		if err != nil {
			return LibraryList{}, err
		}
		items = append(items, body)
	}
	if err := rows.Err(); err != nil {
		return LibraryList{}, err
	}
	return LibraryList{Total: total, Page: page, PageSize: pageSize, Items: items}, nil
}

func decoratePromptListItem(ctx context.Context, db *sql.DB, workspace string, item json.RawMessage) (json.RawMessage, error) {
	var fields map[string]any
	if err := json.Unmarshal(item, &fields); err != nil {
		return nil, err
	}
	id, _ := fields["id"].(string)
	number, err := libraryPromptNumber(ctx, db, workspace, id)
	if err != nil {
		return nil, err
	}
	registry, status, registryID, sourceRef, registryProvenance, err := promptRegistry(ctx, db, workspace, id)
	if err != nil {
		registry, status, registryID, sourceRef, registryProvenance = nil, "", "", "", ""
	}
	eligible, reason := libraryProduction("full_prompt", fields, status)
	replaced, err := promptImageReplaced(ctx, db, workspace, id, fields)
	if err != nil {
		return nil, err
	}
	mother, err := promptSourceMother(ctx, db, workspace, registryID, sourceRef, registryProvenance)
	if err != nil {
		return nil, err
	}
	extra := []any{"code", stableAssetCode("R", id)}
	if registry != nil {
		extra = append(extra, "registry", registry)
	}
	extra = append(extra, "contentEligible", eligible, "productionBlockReason", reason,
		"imageReplaced", replaced, "imageReplaceable", promptImageReplaceable(fields, replaced), "sourceMother", mother)
	body, err := extendJSON(item, extra)
	if err != nil {
		return nil, err
	}
	return setDisplayNumber(body, number), nil
}
