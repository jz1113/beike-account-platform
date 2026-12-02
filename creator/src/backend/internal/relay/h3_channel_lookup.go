package relay

import (
	"context"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
)

// ResolveActiveH3SelfHostEndpoint 查找当前已启用且优先级最高的 MiniMax-H3 自建推理渠道地址与密钥。
func ResolveActiveH3SelfHostEndpoint(ctx context.Context, cfg config.Config) (baseURL, apiKey string, found bool) {
	store, err := openRelayStore(cfg)
	if err != nil {
		return "", "", false
	}
	defer store.close()

	rows, err := store.db.QueryContext(ctx, `
		SELECT c."id", c."protocol", c."baseUrl", c."apiKeysEncrypted"
		FROM "RelayChannel" c
		LEFT JOIN "ChannelModelBinding" b
		  ON b."channelId" = c."id" AND lower(b."canonicalModelId") = 'minimax-h3-image' AND b."modality" = 'image' AND b."enabled" = 1
		WHERE c."status" = 'enabled'
		  AND (lower(c."protocol") = 'minimax_h3' OR b."id" IS NOT NULL)
		ORDER BY c."priority" DESC, c."updatedAt" DESC
	`)
	if err != nil {
		return "", "", false
	}
	defer rows.Close()

	for rows.Next() {
		var chID, proto, rawBase, keysRef string
		if rows.Scan(&chID, &proto, &rawBase, &keysRef) != nil {
			continue
		}
		if strings.ToLower(strings.TrimSpace(proto)) != "minimax_h3" && !gateway.IsMiniMaxH3SelfHostBase(rawBase) {
			continue
		}
		keys, kErr := loadChannelKeys(cfg, chID, rawBase, keysRef)
		if kErr != nil || len(keys) == 0 {
			return strings.TrimRight(strings.TrimSpace(rawBase), "/"), "none", true
		}
		return strings.TrimRight(strings.TrimSpace(rawBase), "/"), keys[0], true
	}
	return "", "", false
}
