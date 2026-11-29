package generate

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"

	"beike.local/cloud/src/backend/internal/httpx"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

// MediaInput carries the posted media data or a receipt lookup into the same operation
// used by the HTTP handler and the background queue.
type MediaInput struct {
	Header http.Header
	Query  url.Values
	Body   io.ReadCloser
	Poll   bool
	// Resolved once from the owned record before the upstream HTTP call.
	pollRoute         *relaydomain.ResolvedRoute
	imagePollTemplate json.RawMessage
}

func MediaInputFrom(r *http.Request) MediaInput {
	return MediaInput{Header: r.Header, Query: r.URL.Query(), Body: r.Body, Poll: r.Method == http.MethodGet}
}

func (input MediaInput) taskScope(ctx context.Context, media string) taskScope {
	return taskScope{workspace: httpx.WorkspaceIn(ctx), media: media, recordID: strings.TrimSpace(input.Header.Get("x-task-record-id")), pollRoute: input.pollRoute}
}

func (input MediaInput) hasBoundPlatformRecord() bool {
	route := input.pollRoute
	return route != nil && route.Mode == "platform" && route.MediaRecordID != "" && route.MediaRecordID == input.Header.Get("x-task-record-id")
}
