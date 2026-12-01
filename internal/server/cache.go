package server

import (
	"context"
	"sync"
	"time"

	"github.com/azubuikeokom/gcp-secret-manager-wrapper/internal/model"
)

// cache holds the last load in memory only. One load runs at a time; callers
// that arrive during a load wait for it instead of starting another.
type cache struct {
	ttl  time.Duration
	load func(context.Context) []model.Secret

	mu        sync.Mutex
	secrets   []model.Secret
	index     map[string]string // project/secret/key -> value
	fetchedAt time.Time
	ready     bool
}

func newCache(ttl time.Duration, load func(context.Context) []model.Secret) *cache {
	return &cache{ttl: ttl, load: load}
}

func (c *cache) get(ctx context.Context, force bool) ([]model.Secret, time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if force || !c.ready || time.Since(c.fetchedAt) > c.ttl {
		c.refreshLocked(ctx)
	}
	return c.secrets, c.fetchedAt
}

func (c *cache) refreshLocked(ctx context.Context) {
	secrets := c.load(ctx)
	idx := make(map[string]string)
	for _, s := range secrets {
		for _, e := range s.Entries {
			idx[indexKey(s.Project, s.Name, e.Key)] = e.Value
		}
	}
	c.secrets, c.index, c.fetchedAt, c.ready = secrets, idx, time.Now(), true
}

func (c *cache) value(ctx context.Context, project, secret, key string) (string, bool) {
	c.get(ctx, false)
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.index[indexKey(project, secret, key)]
	return v, ok
}

func (c *cache) isReady() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ready
}

func indexKey(project, secret, key string) string {
	return project + "\x00" + secret + "\x00" + key
}
