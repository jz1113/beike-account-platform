package assistant

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"

	"beike.local/cloud/src/backend/internal/config"
)

type memoryRecord struct {
	Version      int              `json:"version"`
	Enabled      bool             `json:"enabled"`
	Summary      string           `json:"summary"`
	UpdatedAt    int64            `json:"updatedAt"`
	ClearedAt    int64            `json:"clearedAt"`
	CoveredCount int              `json:"coveredCount"`
	Seen         []string         `json:"seen"`
	Pending      []map[string]any `json:"pending"`
}

func emptyMemory() memoryRecord {
	return memoryRecord{Version: 1, Enabled: true, Seen: []string{}, Pending: []map[string]any{}}
}

func loadMemory(path string) (memoryRecord, error) {
	body, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return emptyMemory(), nil
	}
	if err != nil {
		return memoryRecord{}, err
	}
	var record memoryRecord
	if json.Unmarshal(body, &record) != nil {
		return memoryRecord{}, os.ErrInvalid
	}
	if record.Pending == nil {
		record.Pending = []map[string]any{}
	}
	return record, nil
}

func MemoryPath(cfg config.Config, workspace, threadID string) string {
	sum := sha256.Sum256([]byte(threadID))
	return filepath.Join(cfg.AppDataDir(), "agent-telemetry", workspace, hex.EncodeToString(sum[:])+".json")
}
