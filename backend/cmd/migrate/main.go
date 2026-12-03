// Command migrate applies the backend's SQL migrations to DATABASE_URL.
//
//	go run ./cmd/migrate            apply pending migrations
//	go run ./cmd/migrate -status    list applied and pending migrations
//
// With DB_SCHEMA set (e.g. lyceum_api inside the Portal's Supabase database)
// the schema is created if needed and every table goes into it, leaving the
// rest of the database untouched. Applied migrations are recorded in
// <schema>.schema_migrations, so each runs once.
package main

import (
	"context"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"lyceumconnect/backend/db"
	"lyceumconnect/backend/internal/store"
)

func main() {
	status := flag.Bool("status", false, "list applied and pending migrations, change nothing")
	flag.Parse()

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is not set")
	}
	schema := os.Getenv("DB_SCHEMA")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		log.Fatalf("connect: %v", err)
	}
	defer conn.Close(ctx)

	if schema != "" {
		path, err := store.SearchPath(schema)
		if err != nil {
			log.Fatal(err)
		}
		if !*status {
			if _, err := conn.Exec(ctx, `CREATE SCHEMA IF NOT EXISTS "`+schema+`"`); err != nil {
				log.Fatalf("create schema: %v", err)
			}
		}
		if _, err := conn.Exec(ctx, "SET search_path TO "+path); err != nil {
			log.Fatalf("set search_path: %v", err)
		}
		fmt.Printf("schema: %s\n", schema)
	}

	if !*status {
		if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
			version    TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT now())`); err != nil {
			log.Fatalf("create schema_migrations: %v", err)
		}
	}
	applied := map[string]bool{}
	rows, err := conn.Query(ctx, `SELECT version FROM schema_migrations`)
	if err == nil {
		for rows.Next() {
			var v string
			if rows.Scan(&v) == nil {
				applied[v] = true
			}
		}
		rows.Close()
	}

	files, err := fs.Glob(db.Migrations, "migrations/*.sql")
	if err != nil {
		log.Fatal(err)
	}
	sort.Strings(files)
	pending := 0
	for _, f := range files {
		version := strings.TrimSuffix(strings.TrimPrefix(f, "migrations/"), ".sql")
		if applied[version] {
			fmt.Printf("  applied  %s\n", version)
			continue
		}
		pending++
		if *status {
			fmt.Printf("  pending  %s\n", version)
			continue
		}
		sql, err := db.Migrations.ReadFile(f)
		if err != nil {
			log.Fatal(err)
		}
		// Simple-protocol exec runs the whole file, including any BEGIN/COMMIT.
		if _, err := conn.PgConn().Exec(ctx, string(sql)).ReadAll(); err != nil {
			log.Fatalf("%s failed: %v", version, err)
		}
		if _, err := conn.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, version); err != nil {
			log.Fatalf("record %s: %v", version, err)
		}
		fmt.Printf("  applied  %s  (now)\n", version)
	}
	switch {
	case *status:
		fmt.Printf("%d pending\n", pending)
	case pending == 0:
		fmt.Println("nothing to apply; database is up to date")
	default:
		fmt.Printf("done: %d migration(s) applied\n", pending)
	}
}
