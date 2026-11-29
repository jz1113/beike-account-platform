package gateway

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	metasoOrigin           = "https://metaso.cn"
	MetasoCatalogPath      = "/api/openai/v1/models"
	MetasoImageModel       = "MiniMax-H3-Image"
	MetasoImageSubmitPath  = "/api/minimax/v2/image_generation"
	metasoImageQueryPrefix = "/api/minimax/v2/query/image_generation/"
	MetasoImageMaxRefs     = 3
)

func IsMetasoBase(base string) bool {
	u, err := url.Parse(strings.TrimSpace(base))
	return err == nil && u.Scheme == "https" && strings.EqualFold(u.Host, "metaso.cn") &&
		u.User == nil && !u.ForceQuery && u.RawQuery == "" && u.Fragment == ""
}

type MetasoImageRequest struct {
	Key, OperationID, Prompt, Size string
	References                     []string
}

func (r MetasoImageRequest) Submit(ctx context.Context) (int, []byte, error) {
	body := map[string]any{
		"model": MetasoImageModel, "prompt": r.Prompt, "size": r.Size,
		"output_format": "jpeg", "output_compression": 95,
	}
	if len(r.References) > 0 {
		images := make([]map[string]string, 0, len(r.References))
		for _, ref := range r.References {
			images = append(images, map[string]string{"image_url": ref})
		}
		body["images"] = images
	}
	var headers map[string]string
	if r.OperationID != "" {
		idempotencyKey := uuid.NewSHA1(uuid.NameSpaceURL, []byte(r.OperationID))
		headers = map[string]string{"Idempotency-Key": idempotencyKey.String()}
	}
	return postModelHeaders(ctx, ModelQueueClient(ctx), http.MethodPost, metasoOrigin+MetasoImageSubmitPath, r.Key, body, 60*time.Second, headers)
}

func QueryMetasoImage(ctx context.Context, key, taskID string) (int, []byte, error) {
	return postModelHeaders(ctx, ModelQueueClient(ctx), http.MethodGet,
		metasoOrigin+metasoImageQueryPrefix+url.PathEscape(taskID), key, nil, 8*time.Second, nil)
}
