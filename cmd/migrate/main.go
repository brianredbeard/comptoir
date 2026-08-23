// Command migrate applies the Postgres schema migrations and exits. It lets CI
// (and operators) migrate the app database without booting the full server —
// the server also runs these on startup, so this is idempotent.
package main

import (
	"log"
	"os"

	"github.com/redhat/chatplatform/internal/platform/db"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	// Read only the DB settings (not the full server config) so this tool works
	// with just Postgres available. Same CHATPLATFORM_DB_* vars the server uses.
	connStr := db.ConnString(
		env("CHATPLATFORM_DB_HOST", "localhost"),
		env("CHATPLATFORM_DB_PORT", "5432"),
		env("CHATPLATFORM_DB_NAME", "chatplatform"),
		env("CHATPLATFORM_DB_USER", "chatplatform"),
		env("CHATPLATFORM_DB_PASSWORD", ""),
		env("CHATPLATFORM_DB_SSLMODE", "disable"),
	)

	migrationsPath := env("CHATPLATFORM_MIGRATIONS_PATH", "internal/platform/db/migrations")
	if err := db.RunMigrations(connStr, migrationsPath); err != nil {
		log.Fatalf("migrate: %v", err)
	}
	log.Println("migrate: schema up to date")
}
