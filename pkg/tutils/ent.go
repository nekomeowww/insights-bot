package tutils

import (
	"database/sql"

	"github.com/nekomeowww/insights-bot/internal/configs"
	"github.com/nekomeowww/insights-bot/internal/datastore"
)

// NewTestEnt serializes schema creation across test packages sharing a database.
func NewTestEnt(config *configs.Config) (*datastore.Ent, error) {
	db, err := sql.Open("postgres", config.DB.ConnectionString)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext('insights-bot test schema'))"); err != nil {
		return nil, err
	}

	return datastore.NewEnt()(datastore.NewEntParams{
		Lifecycle: NewEmtpyLifecycle(),
		Configs:   config,
	})
}
