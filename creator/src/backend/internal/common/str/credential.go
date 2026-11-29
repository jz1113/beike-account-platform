package str

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

var credentialField = regexp.MustCompile(`(?i)\b(?:authorization["']?\s*[:=]\s*(?:(?:bearer|basic|key|token)\s+)?|(?:bearer|basic|key|token)\s+|(?:api[ _-]?key|system[ _-]?token|key|token)["']?\s*[:=]\s*)["']?([^\s"',;}{\]\[]+)`)

// RedactCredential removes a provider credential (or its bare token) from diagnostics.
func RedactCredential(message, credential string) string {
	if message == "" || strings.TrimSpace(credential) == "" {
		return message
	}
	return NewCredentialRedactor([]string{credential})(message)
}

// NewCredentialRedactor builds one matcher for a channel or a set of unscoped historical diagnostics.
func NewCredentialRedactor(credentials []string) func(string) string {
	short, long := map[string]bool{}, map[string]bool{}
	for _, value := range credentials {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		bare := value
		if parts := strings.Fields(value); len(parts) == 2 {
			switch strings.ToLower(parts[0]) {
			case "bearer", "basic", "key", "token":
				bare = parts[1]
			}
		}
		if utf8.RuneCountInString(bare) <= 3 {
			short[value], short[bare] = true, true
		} else {
			long[value], long[bare] = true, true
		}
	}
	var pairs []string
	for _, value := range slices.SortedFunc(maps.Keys(long), func(a, b string) int { return cmp.Compare(len(b), len(a)) }) {
		pairs = append(pairs, value, "[redacted]")
	}
	replacer := strings.NewReplacer(pairs...)
	return func(message string) string {
		if short[strings.TrimSpace(message)] {
			return "[redacted]"
		}
		if len(short) != 0 {
			message = credentialField.ReplaceAllStringFunc(message, func(field string) string {
				match := credentialField.FindStringSubmatchIndex(field)
				if short[field[match[2]:match[3]]] {
					return field[:match[2]] + "[redacted]"
				}
				return field
			})
		}
		if len(long) == 0 {
			return message
		}
		return replacer.Replace(message)
	}
}
