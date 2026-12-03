package access

import (
	"context"
	"sync"
	"time"

	"lyceumconnect/backend/internal/models"
)

// roleCache keeps role definitions (which change rarely) in memory for a
// short time, so resolving permissions doesn't cost a database round trip per
// role on every request. Role changes made through this service clear it at
// once; changes made by another server instance show up within the TTL.
// Account status and role assignments are never cached: suspensions and
// access changes still apply on the very next request.
type roleCache struct {
	mu   sync.Mutex
	ttl  time.Duration
	byID map[string]cachedRole
}

type cachedRole struct {
	role *models.RoleDef // nil = known not to exist
	at   time.Time
}

func newRoleCache(ttl time.Duration) *roleCache {
	return &roleCache{ttl: ttl, byID: map[string]cachedRole{}}
}

func (c *roleCache) get(id string) (*models.RoleDef, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.byID[id]
	if !ok || time.Since(e.at) > c.ttl {
		return nil, false
	}
	if e.role == nil {
		return nil, true
	}
	cp := *e.role
	cp.Grants = append([]models.Grant(nil), e.role.Grants...)
	return &cp, true
}

func (c *roleCache) put(id string, r *models.RoleDef) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if r != nil {
		cp := *r
		cp.Grants = append([]models.Grant(nil), r.Grants...)
		r = &cp
	}
	c.byID[id] = cachedRole{role: r, at: time.Now()}
}

func (c *roleCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.byID = map[string]cachedRole{}
}

// role reads a role through the cache.
func (s *Service) role(ctx context.Context, id string) (*models.RoleDef, error) {
	if r, ok := s.roles.get(id); ok {
		return r, nil
	}
	r, err := s.store.GetRole(ctx, id)
	if err != nil {
		return nil, err
	}
	s.roles.put(id, r)
	return r, nil
}
