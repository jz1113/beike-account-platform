package sales

import (
	"database/sql"

	"beike.local/cloud/src/backend/internal/platform/database"
)

// salesStore owns the SQLite handle for a sales request.
type salesStore struct {
	db *sql.DB
}

func openSalesStore(path string) (salesStore, error) {
	db, err := database.OpenRequired(path)
	return salesStore{db: db}, err
}

func (s salesStore) close() {
	_ = s.db.Close()
}

var errSalesRecordNotFound = sql.ErrNoRows
