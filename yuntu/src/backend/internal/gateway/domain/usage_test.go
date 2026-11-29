package domain

import (
	"encoding/json"
	"testing"
)

func TestNormalizeAndExtractUsageTokensFormats(t *testing.T) {
	tests := []struct {
		name       string
		input      map[string]any
		wantPrompt int64
		wantComp   int64
		wantTotal  int64
	}{
		{
			name: "openai snake_case",
			input: map[string]any{
				"usage": map[string]any{
					"prompt_tokens":     float64(1200),
					"completion_tokens": float64(340),
					"total_tokens":      float64(1540),
				},
			},
			wantPrompt: 1200,
			wantComp:   340,
			wantTotal:  1540,
		},
		{
			name: "already normalized camelCase",
			input: map[string]any{
				"promptTokens":     float64(800),
				"completionTokens": float64(220),
				"totalTokens":      float64(1020),
			},
			wantPrompt: 800,
			wantComp:   220,
			wantTotal:  1020,
		},
		{
			name: "anthropic raw input plus cache tokens",
			input: map[string]any{
				"usage": map[string]any{
					"input_tokens":                float64(100),
					"cache_creation_input_tokens": float64(40),
					"cache_read_input_tokens":     float64(60),
					"output_tokens":               float64(55),
				},
			},
			wantPrompt: 200,
			wantComp:   55,
			wantTotal:  255,
		},
		{
			name: "anthropic normalized usage avoids double count",
			input: map[string]any{
				"usage": map[string]any{
					"prompt_tokens":     float64(200),
					"completion_tokens": float64(55),
					"total_tokens":      float64(255),
					"prompt_tokens_details": map[string]any{
						"cached_tokens":         float64(60),
						"cache_creation_tokens": float64(40),
					},
				},
			},
			wantPrompt: 200,
			wantComp:   55,
			wantTotal:  255,
		},
		{
			name: "gemini usageMetadata with thoughts tokens",
			input: map[string]any{
				"usageMetadata": map[string]any{
					"promptTokenCount":     float64(500),
					"candidatesTokenCount": float64(120),
					"thoughtsTokenCount":   float64(80),
					"totalTokenCount":      float64(700),
				},
			},
			wantPrompt: 500,
			wantComp:   200,
			wantTotal:  700,
		},
		{
			name: "responses nested usage and json.Number",
			input: map[string]any{
				"response": map[string]any{
					"usage": map[string]any{
						"input_tokens":  json.Number("950"),
						"output_tokens": json.Number("150"),
					},
				},
			},
			wantPrompt: 950,
			wantComp:   150,
			wantTotal:  1100,
		},
		{
			name: "total only fallback",
			input: map[string]any{
				"usage": map[string]any{
					"total_tokens": "640",
				},
			},
			wantPrompt: 0,
			wantComp:   0,
			wantTotal:  640,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			inTok, outTok, totalTok := ExtractUsageTokens(tc.input)
			if inTok != tc.wantPrompt || outTok != tc.wantComp || totalTok != tc.wantTotal {
				t.Fatalf("ExtractUsageTokens got (%d, %d, %d), want (%d, %d, %d)",
					inTok, outTok, totalTok, tc.wantPrompt, tc.wantComp, tc.wantTotal)
			}
		})
	}
}
