package domain

import "encoding/json"

const PromptSubcategoryPrefix = "prompt_subcategory:"

func CategoryJSON(values []string) string {
	if values == nil {
		values = []string{}
	}
	body, _ := json.Marshal(values)
	return string(body)
}

func CategoryIDList(raw string) []string {
	var parsed []any
	if json.Unmarshal([]byte(raw), &parsed) != nil {
		return nil
	}
	ids := []string{}
	seen := map[string]struct{}{}
	for _, item := range parsed {
		text, ok := item.(string)
		if !ok || text == "" {
			continue
		}
		if _, ok := seen[text]; ok {
			continue
		}
		seen[text] = struct{}{}
		ids = append(ids, text)
	}
	return ids
}

func BuiltinSubcategory(value string) bool {
	switch value {
	case "phone", "case", "earphone", "tablet":
		return true
	default:
		return false
	}
}

func BuiltinFolderID(value string) string {
	return PromptSubcategoryPrefix + "digital_3c:" + value
}
