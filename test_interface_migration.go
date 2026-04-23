//go:build ignore

package main

import (
	"database/sql"
	"fmt"
	"log"
	"strconv"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/joho/godotenv"
	"github.com/redhat/chatplatform/internal/platform/config"
	"github.com/redhat/chatplatform/internal/platform/db"
)

func main() {
	_ = godotenv.Load(".env.dev")
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}

	connStr := db.ConnString(cfg.DB.Host, strconv.Itoa(cfg.DB.Port), cfg.DB.Name, cfg.DB.User, cfg.DB.Password, cfg.DB.SSLMode)
	migrateConn := db.MigrateConnString(connStr)
	
	// Apply migration 39
	m, err := migrate.New("file://internal/platform/db/migrations", migrateConn)
	if err != nil {
		log.Fatal(err)
	}
	defer m.Close()
	
	if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		log.Fatal("up:", err)
	}
	
	v, _, _ := m.Version()
	fmt.Printf("✓ At version %d\n", v)
	
	// Check table exists
	rawConn, err := sql.Open("pgx", connStr)
	if err != nil {
		log.Fatal(err)
	}
	defer rawConn.Close()
	
	var exists bool
	err = rawConn.QueryRow("SELECT EXISTS (SELECT FROM information_schema.tables WHERE table_name = 'workspace_interfaces')").Scan(&exists)
	if err != nil || !exists {
		log.Fatal("✗ workspace_interfaces not found")
	}
	fmt.Println("✓ workspace_interfaces table exists")
	
	// Test down
	m2, _ := migrate.New("file://internal/platform/db/migrations", migrateConn)
	defer m2.Close()
	if err := m2.Steps(-1); err != nil {
		log.Fatal("down:", err)
	}
	fmt.Println("✓ Down migration succeeded")
	
	// Back up
	m3, _ := migrate.New("file://internal/platform/db/migrations", migrateConn)
	defer m3.Close()
	if err := m3.Up(); err != nil && err != migrate.ErrNoChange {
		log.Fatal("up:", err)
	}
	fmt.Println("✓ Re-migrated up")
}
