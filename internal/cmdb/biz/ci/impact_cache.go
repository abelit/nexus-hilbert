package ci

import (
	"encoding/json"
	"time"
)

const (
	defaultImpactCacheTTL        = 10 * time.Second
	defaultImpactCacheMaxEntries = 128
)

type impactCacheEntry struct {
	result  *ImpactResult
	expires time.Time
}

// WithImpactCache configures the bounded cross-request impact result cache.
// A non-positive ttl disables caching. Negative maxEntries leaves the default.
func (u *Usecase) WithImpactCache(ttl time.Duration, maxEntries int) *Usecase {
	if u == nil {
		return u
	}
	u.impactCacheMu.Lock()
	defer u.impactCacheMu.Unlock()
	if ttl <= 0 {
		u.impactCacheTTL = 0
		u.impactCache = nil
		return u
	}
	if maxEntries <= 0 {
		maxEntries = defaultImpactCacheMaxEntries
	}
	u.impactCacheTTL = ttl
	u.impactCacheMax = maxEntries
	u.impactCache = make(map[string]impactCacheEntry)
	return u
}

// InvalidateImpactCache drops every cached impact result. All CI/relation write
// paths call this; exported so operators and tests can force a reset as well.
func (u *Usecase) InvalidateImpactCache() {
	if u == nil {
		return
	}
	u.impactCacheMu.Lock()
	u.impactCache = make(map[string]impactCacheEntry)
	u.impactCacheMu.Unlock()
}

func impactCacheKey(q ImpactQuery) (string, bool) {
	encoded, err := json.Marshal(q)
	if err != nil {
		return "", false
	}
	return string(encoded), true
}

func (u *Usecase) impactCacheGet(key string, now time.Time) (*ImpactResult, bool) {
	if u == nil || key == "" {
		return nil, false
	}
	u.impactCacheMu.Lock()
	defer u.impactCacheMu.Unlock()
	if u.impactCache == nil || u.impactCacheTTL <= 0 {
		return nil, false
	}
	entry, ok := u.impactCache[key]
	if !ok {
		return nil, false
	}
	if !now.Before(entry.expires) {
		delete(u.impactCache, key)
		return nil, false
	}
	return entry.result, true
}

func (u *Usecase) impactCachePut(key string, result *ImpactResult, now time.Time) {
	if u == nil || key == "" || result == nil {
		return
	}
	u.impactCacheMu.Lock()
	defer u.impactCacheMu.Unlock()
	if u.impactCache == nil || u.impactCacheTTL <= 0 {
		return
	}
	if u.impactCacheMax > 0 && len(u.impactCache) >= u.impactCacheMax {
		if _, exists := u.impactCache[key]; !exists {
			var oldestKey string
			var oldest time.Time
			for k, entry := range u.impactCache {
				if oldestKey == "" || entry.expires.Before(oldest) {
					oldestKey, oldest = k, entry.expires
				}
			}
			if oldestKey != "" {
				delete(u.impactCache, oldestKey)
			}
		}
	}
	u.impactCache[key] = impactCacheEntry{result: result, expires: now.Add(u.impactCacheTTL)}
}
