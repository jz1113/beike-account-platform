package generate

import (
	"net/http"

	"beike.local/cloud/src/backend/internal/gateway"
)

func modelTestRequest(request *http.Request, client *http.Client) *http.Request {
	return request.WithContext(gateway.WithModelHTTP(request.Context(), client))
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return fn(request) }

func modelTestHandler(handler http.Handler, client *http.Client) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(w, modelTestRequest(r, client))
	})
}
