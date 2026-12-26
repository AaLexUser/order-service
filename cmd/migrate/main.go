package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"example.com/order-service/internal/config"
	"example.com/order-service/migrations"
	"github.com/golang-migrate/migrate/v4"
)

func main() {
	service := flag.String("service", "orders", "service database: orders, catalog, cart or gateway")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: migrate [-service name] up|down|version")
		fmt.Fprintln(flag.CommandLine.Output(), "  up       apply all pending migrations")
		fmt.Fprintln(flag.CommandLine.Output(), "  down     roll back the last applied migration")
		fmt.Fprintln(flag.CommandLine.Output(), "  version  print the current schema version")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}

	if err := run(*service, flag.Arg(0)); err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
}

func run(service, command string) (err error) {
	var env config.Env
	databaseURL := env.Required("DATABASE_URL")
	if err := env.Err(); err != nil {
		return err
	}

	m, err := migrations.New(service, databaseURL)
	if err != nil {
		return err
	}
	defer func() {
		sourceErr, databaseErr := m.Close()
		err = errors.Join(err, sourceErr, databaseErr)
	}()

	switch command {
	case "up":
		err = m.Up()
	case "down":
		if _, _, versionErr := m.Version(); !errors.Is(versionErr, migrate.ErrNilVersion) {
			err = m.Steps(-1)
		}
	case "version":
	default:
		return fmt.Errorf("unknown command %q, expected up, down or version", command)
	}
	if err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return err
	}

	version, dirty, err := m.Version()
	if errors.Is(err, migrate.ErrNilVersion) {
		fmt.Printf("%s: no migrations applied\n", service)
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Printf("%s: version %d, dirty %t\n", service, version, dirty)
	return nil
}
