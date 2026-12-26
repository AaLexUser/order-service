package migrations

import (
	"database/sql"
	"embed"
	"errors"
	"fmt"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	_ "github.com/jackc/pgx/v5/stdlib"
)

//go:embed */*.sql
var files embed.FS

func New(service, databaseURL string) (*migrate.Migrate, error) {
	source, err := iofs.New(files, service)
	if err != nil {
		return nil, fmt.Errorf("open migrations of service %q: %w", service, err)
	}
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	// The table name contains the service, so a wrong DATABASE_URL cannot make the migrations look applied.
	driver, err := pgx.WithInstance(db, &pgx.Config{MigrationsTable: service + "_schema_migrations"})
	if err != nil {
		return nil, errors.Join(fmt.Errorf("connect to database: %w", err), db.Close())
	}
	return migrate.NewWithInstance("iofs", source, service, driver)
}
