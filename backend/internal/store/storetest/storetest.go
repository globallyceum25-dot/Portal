// Package storetest gives tests a fresh store: in-memory by default, or a real
// Postgres when LC_TEST_DATABASE_URL points at a migrated, disposable database
// (its account, role, audit and request tables are emptied for each test).
package storetest

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"

	"lyceumconnect/backend/internal/store"
)

// New returns an empty store for one test.
func New(t *testing.T) store.Store {
	t.Helper()
	dsn := os.Getenv("LC_TEST_DATABASE_URL")
	if dsn == "" {
		return store.NewMemory()
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("test database: %v", err)
	}
	defer conn.Close(ctx)
	for _, q := range []string{
		`TRUNCATE user_roles, users, audit_log, job_cards, tasks, meetings, announcements, documents, bot_conversation_log CASCADE`,
		`DELETE FROM roles WHERE NOT system`,
		`DELETE FROM tenants WHERE id <> 'lgh'`,
	} {
		if _, err := conn.Exec(ctx, q); err != nil {
			t.Fatalf("reset test database: %v", err)
		}
	}
	s, err := store.NewPostgres(ctx, dsn)
	if err != nil {
		t.Fatalf("test database: %v", err)
	}
	t.Cleanup(s.Close)
	return s
}
