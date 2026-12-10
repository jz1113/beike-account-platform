package gateway

import (
	"beike.local/cloud/src/backend/internal/common/str"
	"beike.local/cloud/src/backend/internal/platform/network"
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

func textRequestContext(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	return context.WithTimeout(ctx, timeout)
}

// AuthenticatedModelClient keeps credentials and request data on the selected origin.
func AuthenticatedModelClient(input *http.Client) *http.Client {
	var client *http.Client
	if input != nil {
		copied := *input
		client = &copied
	} else {
		client = network.SafeClient()
	}
	prior := client.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many model upstream redirects")
		}
		if len(via) > 0 && (!strings.EqualFold(req.URL.Host, via[0].URL.Host) || req.URL.Scheme != via[0].URL.Scheme) {
			return errors.New("cross-origin model authentication redirect refused")
		}
		if prior != nil {
			return prior(req, via)
		}
		return nil
	}
	return client
}

func textHTTPClient(ctx context.Context, client *http.Client) *http.Client {
	if client == nil {
		client = ModelHTTP(ctx)
	}
	return AuthenticatedModelClient(client)
}

// TextRequestNotSent identifies local preparation errors before a model request reaches the HTTP client.
func TextRequestNotSent(err error) bool {
	var local textPreparationError
	return errors.As(err, &local)
}

type textPreparationError struct{ error }

func (e textPreparationError) Unwrap() error { return e.error }

type textRequestError struct {
	message string
	cause   error
}

func (e *textRequestError) Error() string { return e.message }
func (e *textRequestError) Unwrap() error { return e.cause }

func textSafeError(err error, key string) string {
	return str.RedactCredential(err.Error(), key)
}

func redactTextErrorValue(value any, key string) any {
	switch node := value.(type) {
	case string:
		return str.RedactCredential(node, key)
	case map[string]any:
		for name, child := range node {
			if str.RedactCredential(name, key) != name {
				delete(node, name)
				continue
			}
			node[name] = redactTextErrorValue(child, key)
		}
	case []any:
		for i, child := range node {
			node[i] = redactTextErrorValue(child, key)
		}
	}
	return value
}
