package settings

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"time"

	"go.laravel.com/cache"
)

// forever is how long settings stay cached without a TTL. The cache removes
// a value put with no TTL, so this stands in for one that never expires.
const forever = 10 * 365 * 24 * time.Hour

// cacheEntry is what the cache holds for a settings class: its stored
// payloads, with encrypted properties still encrypted.
type cacheEntry struct {
	Properties map[string]json.RawMessage `json:"properties"`
}

// cacheConfig returns how the class's settings are cached: by its
// repository's cache when the class names a repository that has one, or
// else by the default cache.
func (m *Manager) cacheConfig(c *class) CacheConfig {
	if c.repository != "" {
		if config, ok := m.config.RepositoryCaches[c.repository]; ok {
			return config
		}
	}

	return m.config.Cache
}

// caches returns every configured cache: the default and the repositories'.
func (m *Manager) caches() []CacheConfig {
	all := []CacheConfig{m.config.Cache}
	for _, config := range m.config.RepositoryCaches {
		all = append(all, config)
	}

	return all
}

// cacheFor returns the cache for config in ctx's application.
func (m *Manager) cacheFor(ctx context.Context, config CacheConfig) *cache.Cache {
	store := cache.From(ctx)
	if config.Store != "" {
		store = cache.Use(config.Store)
	}
	if config.Memo {
		store = store.Memo()
	}

	return store
}

// cacheKey returns the key the class is cached under: the prefix, the
// resolved prefix, then settings. and its cache key.
func (m *Manager) cacheKey(ctx context.Context, config CacheConfig, c *class) string {
	prefix := ""
	if config.Prefix != "" {
		prefix = config.Prefix + "."
	}
	if m.config.CachePrefix != nil {
		if resolved := m.config.CachePrefix(ctx); resolved != "" {
			prefix += resolved + "."
		}
	}

	return prefix + "settings." + c.cacheKey
}

// loadFromCache fills dst from the cache and reports whether it held the
// class's settings with every current property.
func (m *Manager) loadFromCache(ctx context.Context, c *class, config CacheConfig, dst reflect.Value) (bool, error) {
	entry, found, err := m.cacheFor(ctx, config).Get[cacheEntry](ctx, m.cacheKey(ctx, config, c))
	if err != nil || !found {
		return false, err
	}
	for _, name := range c.names() {
		if _, ok := entry.Properties[name]; !ok {
			return false, nil
		}
	}
	properties, err := decrypted(ctx, c, entry.Properties, c.names())
	if err != nil {
		return false, err
	}
	if err := decode(c, properties, dst); err != nil {
		return false, err
	}

	return true, nil
}

// putCache caches src, the class's settings.
func (m *Manager) putCache(ctx context.Context, c *class, config CacheConfig, src reflect.Value) error {
	payloads, err := encode(ctx, c, src, c.names())
	if err != nil {
		return err
	}
	ttl := config.TTL
	if ttl <= 0 {
		ttl = forever
	}

	return m.cacheFor(ctx, config).Put(ctx, m.cacheKey(ctx, config, c), cacheEntry{Properties: payloads}, ttl)
}

// ClearCache forgets the cached settings of every registered settings class,
// in every configured cache, as settings:clear-cache does.
func (m *Manager) ClearCache(ctx context.Context) error {
	classes, err := m.registered()
	if err != nil {
		return err
	}
	var errs []error
	for _, config := range m.caches() {
		store := m.cacheFor(ctx, config)
		for _, c := range classes {
			errs = append(errs, store.Forget(ctx, m.cacheKey(ctx, config, c)))
		}
	}

	return errors.Join(errs...)
}
