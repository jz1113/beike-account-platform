package catalog

import (
	"database/sql"

	"beike.local/cloud/src/backend/internal/catalog/collection"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	dbcatalog "beike.local/cloud/src/backend/internal/platform/database/catalog"
)

type catalogStore struct {
	db *sql.DB
}

func openCatalogStore(cfg config.Config) (catalogStore, error) {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	return catalogStore{db: db}, err
}

func (s catalogStore) close() {
	_ = s.db.Close()
}

func (s catalogStore) collection() collection.Store {
	return dbcatalog.CollectionStore{DB: s.db}
}
