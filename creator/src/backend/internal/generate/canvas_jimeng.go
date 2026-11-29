package generate

import (
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"

	"beike.local/cloud/src/backend/internal/httpx"
)

func jimengCredentials(cfg config.Config) (string, string) {
	return strings.TrimSpace(cfg.Environment("JIMENG_ACCESS_KEY_ID")), strings.TrimSpace(cfg.Environment("JIMENG_SECRET_ACCESS_KEY"))
}

func queryJimeng(cfg config.Config, w http.ResponseWriter, r *http.Request, client *http.Client, task string) {
	access, secret := jimengCredentials(cfg)
	result, failure := gateway.PollJimeng(r.Context(), client, access, secret, task)
	if failure != nil {
		specializedError(w, failure.Status, failure.Message, failure.Rejected)
		return
	}
	httpx.WriteJSON(w, 200, result)
}
