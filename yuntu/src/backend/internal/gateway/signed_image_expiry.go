package gateway

import (
	"encoding/hex"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ExpiredSignedImageURL reports definite expiry for supported provider result URLs.
// Unknown signing schemes and ambiguous or unsigned URLs have no known deadline.
func ExpiredSignedImageURL(raw string, now time.Time) bool {
	if !strings.HasPrefix(raw, "https://") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	host, ok := strings.CutSuffix(strings.ToLower(u.Hostname()), ".myqcloud.com")
	bucket, region, cos := strings.Cut(host, ".cos.")
	if !ok || !cos || bucket == "" || region == "" || strings.Contains(region, ".") {
		return false
	}

	// COS sends a semicolon inside the signed Unix time interval. ParseQuery
	// rejects a literal semicolon, but providers send both raw and escaped forms.
	query, err := url.ParseQuery(strings.ReplaceAll(u.RawQuery, ";", "%3B"))
	if err != nil {
		return false
	}
	for _, field := range []string{"q-sign-algorithm", "q-ak", "q-signature", "q-sign-time"} {
		values := query[field]
		if len(values) != 1 || values[0] == "" {
			return false
		}
	}
	if signature := query.Get("q-signature"); query.Get("q-sign-algorithm") != "sha1" || len(signature) != 40 {
		return false
	} else if _, err := hex.DecodeString(signature); err != nil {
		return false
	}
	from, until, ok := strings.Cut(query.Get("q-sign-time"), ";")
	start, errStart := strconv.ParseUint(from, 10, 63)
	end, errEnd := strconv.ParseUint(until, 10, 63)
	return ok && errStart == nil && errEnd == nil && start > 0 && end >= start && now.Unix() > int64(end)
}
