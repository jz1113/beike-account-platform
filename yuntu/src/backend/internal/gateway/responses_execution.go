package gateway

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
	"time"
)

// ProbeResponses verifies that this specific key, model, and endpoint can
// produce a completed Responses result.
func ProbeResponses(ctx context.Context, req TextRequest, model string) (int, error) {
	req.Payload = map[string]any{
		"model": model, "max_output_tokens": 256,
		"messages": []map[string]string{{"role": "user", "content": "Reply PONG only."}},
	}
	status, _, err := CompleteResponses(ctx, req)
	return status, err
}

// CompleteResponses 使用标准 OpenAI 多模态消息结构请求 /v1/responses 并归并为统一 choices 形态。
func CompleteResponses(ctx context.Context, req TextRequest) (int, map[string]any, error) {
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	request, model, err := buildResponsesRequest(ctx, req, false)
	if err != nil {
		return 0, nil, textPreparationError{err}
	}
	response, err := AuthenticatedModelClient(req.Client).Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, textBodyLimit+1))
	if err != nil || len(raw) > textBodyLimit {
		return response.StatusCode, nil, errors.New("responses text body incomplete or too large")
	}
	var data map[string]any
	if json.Unmarshal(raw, &data) != nil || response.StatusCode >= 300 || data["error"] != nil || data["status"] != "completed" {
		return response.StatusCode, textFailureUsageReceipt("openai", model, data), responsesFailureError(data, "responses text output not completed", req.APIKey)
	}
	normalized, err := normalizeResponsesData(model, data, "", "")
	if err != nil {
		return response.StatusCode, textFailureUsageReceipt("openai", model, data), err
	}
	return response.StatusCode, normalized, nil
}

type responsesStreamCall struct {
	index     int
	itemID    string
	callID    string
	name      string
	args      strings.Builder
	finalArgs string
}

// StreamResponses 以 OpenAI 官方 Responses API SSE 事件流模式调用 /v1/responses，
// 实时输出 reasoning/content 增量并在 response.completed 时归并为统一 choices 形态。
func StreamResponses(ctx context.Context, req TextRequest, emit func(kind, text string)) (int, map[string]any, error) {
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	request, model, err := buildResponsesRequest(ctx, req, true)
	if err != nil {
		return 0, nil, err
	}
	response, err := AuthenticatedModelClient(req.Client).Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	reader := bufio.NewReaderSize(response.Body, 4096)
	contentType := strings.ToLower(response.Header.Get("Content-Type"))
	isJSONBody := strings.Contains(contentType, "application/json") || (!strings.Contains(contentType, "text/event-stream") && peekNonSpaceByte(reader) == '{')
	if response.StatusCode >= 300 || isJSONBody {
		raw, readErr := io.ReadAll(io.LimitReader(reader, textBodyLimit+1))
		if readErr != nil || len(raw) > textBodyLimit {
			return response.StatusCode, nil, errors.New("responses text body incomplete or too large")
		}
		var data map[string]any
		if json.Unmarshal(raw, &data) != nil || response.StatusCode >= 300 || data["error"] != nil || data["status"] != "completed" {
			return response.StatusCode, textFailureUsageReceipt("openai", model, data), responsesFailureError(data, "responses text output not completed", req.APIKey)
		}
		normalized, normErr := normalizeResponsesData(model, data, "", "")
		if normErr != nil {
			return response.StatusCode, textFailureUsageReceipt("openai", model, data), normErr
		}
		if choices := textArray(normalized["choices"]); emit != nil && len(choices) > 0 {
			msg := textMap(textMap(choices[0])["message"])
			if r := textString(msg["reasoning_content"]); r != "" {
				emit("reasoning", r)
			}
			if c := textString(msg["content"]); c != "" {
				emit("content", c)
			}
		}
		return response.StatusCode, normalized, nil
	}
	var contentBuf, reasoningBuf strings.Builder
	var completedResp, failedResp map[string]any
	callsByIndex := map[int]*responsesStreamCall{}
	callsByID := map[string]*responsesStreamCall{}
	callOrder := []int{}
	ensureCall := func(idx int, itemID string) *responsesStreamCall {
		if itemID != "" {
			if existing, ok := callsByID[itemID]; ok {
				return existing
			}
		}
		if existing, ok := callsByIndex[idx]; ok {
			if itemID != "" {
				callsByID[itemID] = existing
			}
			return existing
		}
		c := &responsesStreamCall{index: idx, itemID: itemID}
		callsByIndex[idx] = c
		if itemID != "" {
			callsByID[itemID] = c
		}
		callOrder = append(callOrder, idx)
		return c
	}
	finished := false
	streamErr := readTextSSE(reader, func(event string, raw []byte) (bool, error) {
		evt, parseErr := textSSEJSON(event, raw)
		if evt != nil {
			if resp := textMap(evt["response"]); resp != nil && (event == "response.failed" || evt["type"] == "response.failed" || evt["type"] == "error") {
				failedResp = resp
			} else if evt["error"] != nil {
				failedResp = evt
			}
		}
		if parseErr != nil {
			return false, responsesFailureError(failedResp, parseErr.Error(), req.APIKey)
		}
		if evt == nil {
			return false, nil
		}
		evtType := textString(evt["type"])
		if evtType == "" {
			evtType = event
		}
		switch evtType {
		case "response.output_text.delta":
			delta := textString(evt["delta"])
			if delta != "" {
				contentBuf.WriteString(delta)
				if emit != nil {
					emit("content", delta)
				}
			}
		case "response.output_text.done":
			if contentBuf.Len() == 0 {
				if doneText := textString(evt["text"]); doneText != "" {
					contentBuf.WriteString(doneText)
					if emit != nil {
						emit("content", doneText)
					}
				}
			}
		case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
			delta := textString(evt["delta"])
			if delta != "" {
				reasoningBuf.WriteString(delta)
				if emit != nil {
					emit("reasoning", delta)
				}
			}
		case "response.output_item.added", "response.output_item.done":
			item := textMap(evt["item"])
			if item == nil {
				break
			}
			if item["type"] == "function_call" {
				idx := intFromAny(evt["output_index"])
				c := ensureCall(idx, textString(item["id"]))
				if cid := textString(item["call_id"]); cid != "" {
					c.callID = cid
				}
				if name := textString(item["name"]); name != "" {
					c.name = name
				}
				if args := textString(item["arguments"]); args != "" {
					c.finalArgs = args
				}
			}
		case "response.function_call_arguments.delta":
			idx := intFromAny(evt["output_index"])
			c := ensureCall(idx, textString(evt["item_id"]))
			c.args.WriteString(textString(evt["delta"]))
		case "response.function_call_arguments.done":
			idx := intFromAny(evt["output_index"])
			c := ensureCall(idx, textString(evt["item_id"]))
			if args := textString(evt["arguments"]); args != "" {
				c.finalArgs = args
			}
		case "response.completed":
			finished = true
			completedResp = textMap(evt["response"])
			return true, nil
		case "response.incomplete", "response.failed":
			resp := textMap(evt["response"])
			failedResp = resp
			return false, responsesFailureError(resp, "responses stream "+strings.TrimPrefix(evtType, "response."), req.APIKey)
		}
		return false, nil
	})
	responsesFailureReceipt := func(source map[string]any) map[string]any {
		receipt := streamFailureReceipt("openai", model, source)
		if id := response.Header.Get("x-request-id"); id != "" {
			receipt["requestId"] = id
		}
		return receipt
	}
	if streamErr != nil {
		receiptSource := failedResp
		if receiptSource == nil {
			receiptSource = completedResp
		}
		return response.StatusCode, responsesFailureReceipt(receiptSource), streamErr
	}
	if !finished || completedResp == nil {
		receipt := textFailureUsageReceipt("openai", model, completedResp)
		if id := response.Header.Get("x-request-id"); id != "" {
			receipt["requestId"] = id
		}
		return response.StatusCode, receipt, errors.New("responses stream ended without completion marker")
	}
	if completedResp["error"] != nil || (completedResp["status"] != nil && completedResp["status"] != "completed") {
		receipt := textFailureUsageReceipt("openai", model, completedResp)
		if id := response.Header.Get("x-request-id"); id != "" {
			receipt["requestId"] = id
		}
		return response.StatusCode, receipt, responsesFailureError(completedResp, "responses text output not completed", req.APIKey)
	}
	if len(textArray(completedResp["output"])) == 0 && len(callOrder) > 0 {
		sort.Ints(callOrder)
		synthetic := make([]any, 0, len(callOrder))
		for _, idx := range callOrder {
			c := callsByIndex[idx]
			args := c.finalArgs
			if args == "" {
				args = c.args.String()
			}
			synthetic = append(synthetic, map[string]any{
				"type": "function_call", "id": c.itemID, "call_id": c.callID, "name": c.name, "arguments": args,
			})
		}
		completedResp["output"] = synthetic
	}
	normalized, normErr := normalizeResponsesData(model, completedResp, contentBuf.String(), reasoningBuf.String())
	if normErr != nil {
		return response.StatusCode, textFailureUsageReceipt("openai", model, completedResp), normErr
	}
	return response.StatusCode, normalized, nil
}

func peekNonSpaceByte(br *bufio.Reader) byte {
	for {
		b, err := br.Peek(1)
		if err != nil || len(b) == 0 {
			return 0
		}
		if b[0] == ' ' || b[0] == '\t' || b[0] == '\r' || b[0] == '\n' {
			_, _ = br.ReadByte()
			continue
		}
		return b[0]
	}
}

func intFromAny(value any) int {
	switch v := value.(type) {
	case int:
		return v
	case float64:
		return int(v)
	case int64:
		return int(v)
	default:
		return 0
	}
}
