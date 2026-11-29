package assistant

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/iotest"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/database"
)

func TestAssistantVideoMedia(t *testing.T) {
	t.Setenv("AZHUO_CACHE_DIR", t.TempDir())
	handler := Media(config.Config{})
	webm := append([]byte{0x1A, 0x45, 0xDF, 0xA3}, []byte("rest")...)
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/assistant/media", strings.NewReader(string(webm)))
	request.Header.Set("Content-Type", "video/webm")
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "/storage/local/assistant-attachments/") || !strings.Contains(response.Body.String(), ".webm") {
		t.Fatalf("save %d %s", response.Code, response.Body.String())
	}
	unsupported := httptest.NewRecorder()
	badType := httptest.NewRequest(http.MethodPost, "/api/assistant/media", strings.NewReader("video"))
	badType.Header.Set("Content-Type", "video/avi")
	handler.ServeHTTP(unsupported, badType)
	if unsupported.Code != http.StatusUnsupportedMediaType || !strings.Contains(unsupported.Body.String(), "目前支持 MP4、MOV 和 WebM 视频") {
		t.Fatalf("type %d %s", unsupported.Code, unsupported.Body.String())
	}
	mismatch := httptest.NewRecorder()
	badBody := httptest.NewRequest(http.MethodPost, "/api/assistant/media", strings.NewReader(strings.Repeat("0", 12)))
	badBody.Header.Set("Content-Type", "video/mp4")
	handler.ServeHTTP(mismatch, badBody)
	if mismatch.Code != http.StatusBadRequest || !strings.Contains(mismatch.Body.String(), "视频内容与文件格式不匹配") {
		t.Fatalf("header %d %s", mismatch.Code, mismatch.Body.String())
	}
	empty := httptest.NewRecorder()
	emptyReq := httptest.NewRequest(http.MethodPost, "/api/assistant/media", strings.NewReader(""))
	emptyReq.Header.Set("Content-Type", "video/mp4")
	handler.ServeHTTP(empty, emptyReq)
	if empty.Code != http.StatusBadRequest || !strings.Contains(empty.Body.String(), "附件内容不能为空") {
		t.Fatalf("empty %d %s", empty.Code, empty.Body.String())
	}
	_ = os.RemoveAll(os.Getenv("AZHUO_CACHE_DIR"))
}

func TestAssistantImageMedia(t *testing.T) {
	t.Setenv("AZHUO_CACHE_DIR", t.TempDir())
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	handler := Media(config.Config{})
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/assistant/media", &encoded)
	request.Header.Set("Content-Type", "image/png")
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), ".jpg") {
		t.Fatalf("image %d %s", response.Code, response.Body.String())
	}
}

func TestAssistantMediaChecksThreadBeforeAndAfterReadingBody(t *testing.T) {
	cfg := deliveryConfig(t)
	dir := t.TempDir()
	t.Setenv("AZHUO_CACHE_DIR", dir)
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	markDeleted := func(id string) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO AssistantThread (id, workspaceId, messagesJson) VALUES (?, 'local', ?)`, id, DeletedThreadMessages); err != nil {
			t.Fatal(err)
		}
	}
	markDeleted("already-deleted")
	handler := Media(cfg)
	webm := "\x1a\x45\xdf\xa3" + "rest"
	for _, id := range []string{"already-deleted", "deleted-while-reading", "unsaved-thread"} {
		body := strings.NewReader(webm)
		request := httptest.NewRequest(http.MethodPost, "/api/assistant/media", body)
		request.Header.Set("X-Assistant-Thread-Id", id)
		request.Header.Set("Content-Type", "video/webm")
		switch id {
		case "already-deleted":
			request.Body = io.NopCloser(iotest.ErrReader(errors.New("unexpected body read")))
		case "deleted-while-reading":
			request.Body = io.NopCloser(onFirstMediaRead{Reader: body, first: sync.OnceFunc(func() { markDeleted(id) })})
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		want := http.StatusGone
		if id == "unsaved-thread" {
			want = http.StatusOK
		}
		if response.Code != want {
			t.Fatalf("%s: got %d, want %d: %s", id, response.Code, want, response.Body.String())
		}
	}
	files, err := os.ReadDir(filepath.Join(dir, "local", "assistant-attachments"))
	if err != nil || len(files) != 1 {
		t.Fatalf("wanted only the unsaved thread attachment, got %v: %v", files, err)
	}
}

type onFirstMediaRead struct {
	io.Reader
	first func()
}

func (r onFirstMediaRead) Read(body []byte) (int, error) {
	r.first()
	return r.Reader.Read(body)
}

func TestOrientImageRotatesClockwise(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 2, 1))
	source.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	source.SetRGBA(1, 0, color.RGBA{B: 255, A: 255})
	rotated := orientImage(source, 6)
	if rotated.Bounds().Dx() != 1 || rotated.Bounds().Dy() != 2 {
		t.Fatalf("size %v", rotated.Bounds())
	}
	top := rotated.At(0, 0)
	bottom := rotated.At(0, 1)
	if top != (color.RGBA{R: 255, A: 255}) || bottom != (color.RGBA{B: 255, A: 255}) {
		t.Fatalf("top %v bottom %v", top, bottom)
	}
}

func TestTurnMessagesReadExistingMemoryWithoutChangingIt(t *testing.T) {
	t.Setenv("AZHUO_DATA_DIR", t.TempDir())
	cfg := config.Config{}
	const threadID = "existing-thread"
	saved := []byte(`{"version":1,"enabled":true,"summary":"既有会话记忆","coveredCount":2,"pending":[{"legacy":"keep"}]}`)
	path := MemoryPath(cfg, "original", threadID)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, saved, 0o600); err != nil {
		t.Fatal(err)
	}
	payload := map[string]json.RawMessage{"messages": json.RawMessage(`[{"role":"user","content":"本轮问题"}]`)}
	for _, workspace := range []string{"original", "another"} {
		request := httptest.NewRequest(http.MethodPost, "/api/assistant/turn/start", nil)
		request = request.WithContext(httpx.WithWorkspace(request.Context(), workspace))
		messages, _, err := turnMessages(cfg, request, threadID, payload)
		if err != nil {
			t.Fatal(err)
		}
		hasMemory := false
		for _, message := range messages {
			if message["role"] == "system" && message["content"] == "会话记忆：既有会话记忆" {
				hasMemory = true
			}
		}
		if hasMemory != (workspace == "original") {
			t.Fatalf("unexpected memory for workspace %s: %v", workspace, messages)
		}
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(saved, got) {
		t.Fatalf("reading a turn changed stored memory: %v", err)
	}
}
