// Command server is the Lyceum Connect backend entrypoint (Phase 0 spine).
// It selects a Postgres store when DATABASE_URL is set, otherwise an in-memory
// store so the API runs with zero external dependencies for local development.
package main

import (
	"context"
	"log"
	_ "time/tzdata" // reference years follow REF_TIMEZONE even where the OS has no zone data

	"lyceumconnect/backend/internal/access"
	"lyceumconnect/backend/internal/catalog"
	"lyceumconnect/backend/internal/config"
	"lyceumconnect/backend/internal/knowledge"
	"lyceumconnect/backend/internal/server"
	"lyceumconnect/backend/internal/store"
)

func main() {
	cfg := config.Load()

	var s store.Store
	if cfg.DatabaseURL != "" {
		pg, err := store.NewPostgres(context.Background(), cfg.DatabaseURL, cfg.DBSchema)
		if err != nil {
			log.Fatalf("postgres: %v", err)
		}
		s = pg
		if cfg.DBSchema != "" {
			log.Printf("store: postgres (schema %s)", cfg.DBSchema)
		} else {
			log.Printf("store: postgres")
		}
	} else {
		s = store.NewMemory()
		log.Printf("store: in-memory (set DATABASE_URL for Postgres)")
	}
	defer s.Close()

	// Prime the Knowledge Center with the initial document sync (spec §4).
	if n, err := knowledge.NewSyncer(knowledge.EmptySource{}, s).Sync(context.Background()); err != nil {
		log.Printf("knowledge sync failed: %v", err)
	} else {
		log.Printf("knowledge: %d documents cached", n)
	}

	if cfg.DevAuth {
		log.Printf("dev auth ENABLED — POST /api/auth/dev-login is available")
	}
	if !cfg.Entra.Configured() {
		log.Printf("Entra ID SSO not configured — SSO endpoints return 501")
	}

	// Access control: make sure the built-in roles exist (and the locked Super
	// Admin role covers the whole permission catalog).
	acc := access.New(s, cfg.BootstrapSuperAdmins)
	if err := acc.EnsureSystemRoles(context.Background()); err != nil {
		log.Fatalf("access control setup: %v", err)
	}
	// Service catalog: load the default categories, services and forms on
	// first start (never over an administrator's edits).
	if err := catalog.New(s).EnsureDefaults(context.Background()); err != nil {
		log.Fatalf("service catalog setup: %v", err)
	}
	if len(cfg.BootstrapSuperAdmins) > 0 {
		log.Printf("first Super Admin: %d bootstrap email(s) configured", len(cfg.BootstrapSuperAdmins))
	}
	if !cfg.DevAuth && cfg.JWTSecret == "dev-insecure-change-me" {
		log.Fatal("JWT_SECRET must be set to a strong secret outside development (DEV_AUTH=false)")
	}

	e := server.New(cfg, s, acc)
	log.Printf("Lyceum Connect API on :%s", cfg.Port)
	if err := e.Start(":" + cfg.Port); err != nil {
		log.Fatal(err)
	}
}
