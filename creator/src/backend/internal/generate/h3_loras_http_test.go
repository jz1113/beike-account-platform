package generate

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	"beike.local/cloud/src/backend/internal/platform/database/migrate"
)

func TestH3LorasIgnoresNonSelfHostRelayHeader(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/loras" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"lora_root":"/root/autodl-tmp/loras",
			"active_lora":null,
			"loras":[
				{"alias":"character_swap","filename":"h3_image_character_swap_v1.safetensors","path":"/root/autodl-tmp/loras/character_swap/h3_image_character_swap_v1.safetensors","size_mb":147.92,"is_active":false},
				{"alias":"outpaint","filename":"minimax-h3-image-outpaint.safetensors","path":"/root/autodl-tmp/loras/outpaint/minimax-h3-image-outpaint.safetensors","size_mb":147.92,"is_active":false},
				{"alias":"pose_transfer","filename":"minimax-h3-image_pose-transfer_v2.safetensors","path":"/root/autodl-tmp/loras/pose_transfer/minimax-h3-image_pose-transfer_v2.safetensors","size_mb":284.47,"is_active":false,"title":"姿态迁移测试","description":"自定义说明"}
			]
		}`))
	}))
	defer srv.Close()

	dbPath := filepath.Join(t.TempDir(), "h3_loras.db")
	root, _ := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err := migrate.Run(dbPath, root, false); err != nil {
		t.Fatal(err)
	}
	db, err := database.OpenRequired(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		INSERT INTO "RelayChannel" ("id","name","protocol","baseUrl","apiKeysEncrypted","status","priority","createdAt","updatedAt")
		VALUES ('ch_h3_test','MiniMax-H3 自建测试','minimax_h3',?,'','enabled',135,1,1)
	`, srv.URL)
	_ = db.Close()
	if err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{DatabaseURL: "file:" + dbPath, NodeEnv: "development"}
	req := httptest.NewRequest(http.MethodGet, "/api/generate/h3-loras", nil)
	req.Header.Set("x-custom-base-url", "https://ai.comfly.org")
	req.Header.Set("x-custom-api-key", "sk-polluted")
	res := httptest.NewRecorder()

	H3Loras(cfg).ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", res.Code, res.Body.String())
	}

	var body struct {
		Success   bool   `json:"success"`
		Supported bool   `json:"supported"`
		BaseURL   string `json:"baseUrl"`
		Loras     []struct {
			Alias       string `json:"alias"`
			Title       string `json:"title"`
			Description string `json:"description"`
		} `json:"loras"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response failed: %v", err)
	}
	if !body.Success || !body.Supported {
		t.Fatalf("expected supported=true, got %+v", body)
	}
	if body.BaseURL != srv.URL {
		t.Fatalf("expected resolved channel baseUrl %q, got %q", srv.URL, body.BaseURL)
	}
	if len(body.Loras) != 3 {
		t.Fatalf("expected 3 loras, got %d (%+v)", len(body.Loras), body.Loras)
	}
	if body.Loras[2].Title != "姿态迁移测试" || body.Loras[2].Description != "自定义说明" {
		t.Fatalf("expected optional metadata to pass through, got %+v", body.Loras[2])
	}
}
