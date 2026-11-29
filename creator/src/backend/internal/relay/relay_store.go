package relay

import (
	"database/sql"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
)

type relayStore struct {
	db *sql.DB
}

func openRelayStore(cfg config.Config) (relayStore, error) {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	return relayStore{db: db}, err
}

func (s relayStore) close() {
	_ = s.db.Close()
}

var errRelayNoRows = sql.ErrNoRows

func (s relayStore) available() bool {
	return s.db != nil
}
