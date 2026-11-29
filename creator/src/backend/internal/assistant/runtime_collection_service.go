package assistant

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/catalog/collection"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/network"
)

// Restrict recognition to a standalone ID or an explicit collection request, so
// ordinary messages containing numbers never silently trigger a paid model call.
var directProductPattern = regexp.MustCompile(`(?i)^\s*(?:(?:请|帮我|麻烦)?\s*(?:用万邦)?\s*(?:采集|收集|获取|解析)\s*)?(京东|jd|淘宝|天猫|taobao|tmall|1688|拼多多|pdd)?\s*(?:商品\s*)?(?:id|编号|号码)?\s*[:：#]?\s*(\d{7,20})\s*$`)

func directProductID(text string) (string, string, bool) {
	m := directProductPattern.FindStringSubmatch(text)
	if m == nil {
		return "", "", false
	}
	platform := "jd"
	switch strings.ToLower(m[1]) {
	case "淘宝", "天猫", "taobao", "tmall":
		platform = "taobao"
	case "1688":
		platform = "1688"
	case "拼多多", "pdd":
		platform = "pinduoduo"
	}
	return m[2], platform, true
}

func finishProductCollection(ctx context.Context, cfg config.Config, send func(map[string]any), persist func(map[string]any), workspace, turnID, threadID, id, platform string, refresh bool, wanbangKey, wanbangSecret string) {
	send(map[string]any{"type": "status", "message": "正在查询商品资料，缓存未命中时需要等待京东采集服务返回…"})
	send(map[string]any{"type": "tool_call", "name": "collect_product", "displayName": "万邦商品采集", "status": "running"})
	var body map[string]any
	store, err := openRuntimeStore(cfg)
	if err != nil {
		body = map[string]any{"success": false, "error": "无法打开商品数据库"}
	} else {
		defer store.close()
		result := collection.Product(ctx, store.collection(), workspace, map[string]any{"url": id, "platform": platform, "forceRefresh": refresh}, wanbangKey, wanbangSecret, network.SafeClient())
		encoded, _ := json.Marshal(result.Body)
		_ = json.Unmarshal(encoded, &body)
	}
	text := "商品采集失败。"
	var widget map[string]any
	widget, _ = body["product"].(map[string]any)
	status, toolStatus, reason := "failed", "error", "未获取到完整商品信息"
	if body["success"] == true && widget != nil {
		widget["allImages"] = widget["images"]
		widget["apiUsed"] = body["apiUsed"]
		status, toolStatus, reason = "completed", "done", ""
		text = "商品采集完成，未调用 AI 模型。"
		if body["fromCache"] == true {
			text = "已复用商品采集结果，未重复调用采集服务或 AI 模型。"
		}
	} else if message, ok := body["error"].(string); ok {
		reason = redactTurnError(message, wanbangKey, wanbangSecret)
		text = "商品采集失败：" + reason + "。未调用 AI 模型。"
	}
	item := map[string]any{"id": newRuntimeID("tool"), "kind": "toolCall", "name": "collect_product", "displayName": "万邦商品采集", "args": id, "status": toolStatus, "summary": text, "createdAt": time.Now().UnixMilli()}
	persist(item)
	send(map[string]any{"type": "tool_result", "name": "collect_product", "displayName": "万邦商品采集", "status": toolStatus, "detail": text})
	message := map[string]any{"id": newRuntimeID("msg"), "kind": "agentMessage", "content": text, "status": "done", "productWidget": widget}
	persist(message)
	publishTurnResult(ctx, cfg, send, workspace, turnID, threadID, turnResult{
		status: status, model: "direct-collection", message: reason, items: []map[string]any{item, message}, widget: widget,
	})
}
