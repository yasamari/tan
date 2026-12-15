package migrations

import (
	"embed"

	"github.com/uptrace/bun/migrate"
)

//go:embed *.sql
var sqlMigrations embed.FS

// New discovers and returns embedded SQL database migrations.
func New() (*migrate.Migrations, error) {
	m := migrate.NewMigrations()
	if err := m.Discover(sqlMigrations); err != nil {
		return nil, err
	}
	return m, nil
}
