// Package knowledge implements the Knowledge Center document sync (spec §4):
// metadata is pulled from a Source (OneDrive/SharePoint in production) and cached
// into the portal DB. The pattern is scheduled sync + on-demand fetch.
//
// The Source is an interface so the real Microsoft Graph adapter and the seed
// adapter are interchangeable — the same swap-behind-a-config-gate approach used
// for Entra SSO. Only the seed source is wired now; GraphSource is the seam.
package knowledge

import (
	"context"
	"log"
	"time"

	"lyceumconnect/backend/internal/models"
	"lyceumconnect/backend/internal/store"
)

// Source produces document metadata to be cached.
type Source interface {
	Name() string
	Fetch(ctx context.Context) ([]models.Document, error)
}

// Syncer upserts a source's documents into the store.
type Syncer struct {
	source Source
	store  store.Store
}

func NewSyncer(src Source, s store.Store) *Syncer { return &Syncer{source: src, store: s} }

// Sync fetches from the source and caches metadata. Idempotent: documents are
// upserted by ID, so re-running refreshes rather than duplicates.
func (s *Syncer) Sync(ctx context.Context) (int, error) {
	docs, err := s.source.Fetch(ctx)
	if err != nil {
		return 0, err
	}
	for i := range docs {
		docs[i].UpdatedAt = time.Now().UTC()
		if err := s.store.UpsertDocument(ctx, &docs[i]); err != nil {
			return 0, err
		}
	}
	log.Printf("knowledge: synced %d documents from %s", len(docs), s.source.Name())
	return len(docs), nil
}

// EmptySource is used until a real document source (the Microsoft Graph /
// OneDrive adapter) is configured: the Knowledge Center starts empty and only
// shows documents that come from a real source. There is no built-in sample
// catalog.
type EmptySource struct{}

func (EmptySource) Name() string { return "none" }

func (EmptySource) Fetch(_ context.Context) ([]models.Document, error) { return nil, nil }
