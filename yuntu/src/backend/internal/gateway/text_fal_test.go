package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestFalVisionCompletesTextAndImagesOnDirectChannel(t *testing.T) {
	const image = "https://example.com/reference.jpg"
	payload := textTestPayload("fal-vision-gpt-6.2-sol")
	textArray(payload["messages"])[1] = map[string]any{"role": "user", "content": []any{
		map[string]any{"type": "text", "text": "Describe this image"},
		map[string]any{"type": "image_url", "image_url": map[string]any{"url": image}},
	}}
	calls := 0
	client := &http.Client{Transport: modelTransportProbe(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "POST" || r.URL.String() != "https://fal.run/openrouter/router/vision" || r.Header.Get("Authorization") != "Key fake-fal-key" {
			t.Fatalf("unexpected Fal destination or authorization: %s", r.URL)
		}
		var wire map[string]any
		if err := json.NewDecoder(r.Body).Decode(&wire); err != nil {
			t.Fatal(err)
		}
		want := map[string]any{
			"model": "openai/gpt-6.2-sol", "system_prompt": "Be precise", "prompt": "user: Describe this image\n[Image 1]",
			"image_urls": []any{image}, "max_tokens": float64(4096),
		}
		if !reflect.DeepEqual(wire, want) {
			t.Fatalf("Fal input = %#v, want %#v", wire, want)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(
			`{"output":"A red jacket","usage":{"total_tokens":18}}`,
		))}, nil
	})}
	req := TextRequest{BaseURL: "https://queue.fal.run", APIKey: "fake-fal-key", Protocol: "fal", Payload: payload, Client: client}
	var delta string
	status, result, err := StreamText(context.Background(), req, func(kind, text string) {
		if kind != "content" {
			t.Fatalf("unexpected delta kind: %s", kind)
		}
		delta += text
	})
	if err != nil || status != 200 || textTestMessage(result)["content"] != "A red jacket" || delta != "A red jacket" || calls != 1 {
		t.Fatalf("status=%d result=%#v delta=%q calls=%d err=%v", status, result, delta, calls, err)
	}
	req.BaseURL = "https://ai.comfly.org/fal"
	if _, _, err := CompleteText(context.Background(), req); err == nil || calls != 1 {
		t.Fatalf("relayed Fal Vision should be rejected before dispatch: calls=%d err=%v", calls, err)
	}
}
