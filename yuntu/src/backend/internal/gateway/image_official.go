package gateway

import (
	"beike.local/cloud/src/backend/internal/common/str"

	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"beike.local/cloud/src/backend/internal/platform/network"
)

const officialImageResponseLimit = 32 << 20

func isOfficialImage2(base, model string) bool {
	return IsOpenAIImageOrigin(base) && (model == "gpt-image-2" || model == "gpt-image-2-2026-04-21")
}

type officialImageConnectionError struct {
	requestID string
	cause     error
}

func (e officialImageConnectionError) Error() string {
	return "OpenAI 图片接口在返回结果前断开连接（请求追踪号：" + e.requestID + "）"
}

func (e officialImageConnectionError) Unwrap() error { return e.cause }

func submitOfficialImage2(req ImageRequest, adapted imageAdapted) (ImageSubmitResult, error) {
	ctx, cancel := context.WithTimeout(req.context(), 5*time.Minute)
	defer cancel()
	var body io.Reader
	contentType := "application/json"
	if adapted.useEdits {
		form, kind, err := buildImageEditBody(ctx, adapted.payload, req.Workspace, req.Production)
		if err != nil {
			return ImageSubmitResult{}, err
		}
		body, contentType = form, kind
	} else {
		data, err := json.Marshal(adapted.payload)
		if err != nil {
			return ImageSubmitResult{}, err
		}
		body = bytes.NewReader(data)
	}
	wire, err := http.NewRequestWithContext(ctx, http.MethodPost, OpenAIOfficialBaseURL+"/v1/images/"+adapted.Endpoint, body)
	if err != nil {
		return ImageSubmitResult{}, err
	}
	requestID, err := str.RandomHexID()
	if err != nil {
		return ImageSubmitResult{}, err
	}
	wire.Header.Set("X-Client-Request-Id", "beike-image-"+requestID)
	wire.Header.Set("Authorization", "Bearer "+req.APIKey)
	wire.Header.Set("Content-Type", contentType)
	wire.GetBody = nil // A paid request with a consumed body must not be replayed by HTTP/2.
	// Keep a paid POST on the chosen official endpoint and never replay a disconnect.
	response, err := network.WithHTTP2KeepAlive(ModelQueueClient(wire.Context())).Do(wire)
	if err != nil {
		return ImageSubmitResult{}, officialImageConnectionError{wire.Header.Get("X-Client-Request-Id"), err}
	}
	defer response.Body.Close()
	result := ImageSubmitResult{Status: response.StatusCode, Adapted: adapted}
	raw, err := io.ReadAll(io.LimitReader(response.Body, officialImageResponseLimit+1))
	if len(raw) > officialImageResponseLimit {
		err = errors.New("OpenAI image response exceeds size limit")
	}
	if err == nil {
		err = json.Unmarshal(raw, &result.Data)
	}
	// An HTTP rejection is known even when the error body isn't valid JSON.
	if result.Status < 200 || result.Status >= 300 {
		return result, nil
	}
	if err != nil {
		return result, officialImageConnectionError{wire.Header.Get("X-Client-Request-Id"), err}
	}
	_, result.Direct = imageOutcome(result.Data)
	return result, nil
}
