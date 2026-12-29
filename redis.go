package aetherupload

import (
	"errors"
	"path"
	"sort"
	"sync"
	"time"
)

// Redis is the minimal Redis port used by instant completion. Hosts can
// inject their own client; NewMemoryRedis and NewRedisClient are built in.
type Redis interface {
	Get(key string) (string, bool, error)
	SetEX(key string, ttlSeconds int, value string) error
	Del(keys ...string) error
	Exists(key string) (bool, error)
	Keys(pattern string) ([]string, error)
	HGet(key, field string) (string, bool, error)
	HExists(key, field string) (bool, error)
	HDel(key string, fields ...string) error
}

// RedisScanner is an optional interface for Redis clients that support
// cursor-based iteration (SCAN). When implemented, bulk cleanup avoids the
// blocking KEYS command. ScanEach must hand matching keys to fn in batches
// (count is a hint) and stop if fn returns an error.
type RedisScanner interface {
	ScanEach(match string, count int, fn func(keys []string) error) error
}

const (
	// RedisKeyPrefix is the key prefix for per-record saved paths.
	RedisKeyPrefix = "aetherupload:resource:"
	// LegacyRedisHashKey is the deprecated single-hash layout, still read as fallback.
	LegacyRedisHashKey = "aetherupload_resource"
	// DefaultRedisExpireSeconds is the default 7-day TTL.
	DefaultRedisExpireSeconds = 604800

	memoryRedisSweepEvery    = 256
	memoryRedisSweepInterval = time.Minute
)

// MemoryRedis is an in-process Redis stand-in (tests, single-process hosts).
type MemoryRedis struct {
	mu        sync.Mutex
	strings   map[string]memRedisEntry
	hashes    map[string]map[string]string
	writes    int
	lastSweep time.Time
}

type memRedisEntry struct {
	value     string
	expiresAt time.Time // zero means no expiry
	ttl       int
}

// NewMemoryRedis creates an empty in-memory Redis.
func NewMemoryRedis() *MemoryRedis {
	return &MemoryRedis{
		strings: make(map[string]memRedisEntry),
		hashes:  make(map[string]map[string]string),
	}
}

func (m *MemoryRedis) liveEntry(key string) (memRedisEntry, bool) {
	e, ok := m.strings[key]
	if !ok {
		return e, false
	}
	if !e.expiresAt.IsZero() && !time.Now().Before(e.expiresAt) {
		delete(m.strings, key)
		return e, false
	}
	return e, true
}

func (m *MemoryRedis) Get(key string) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.liveEntry(key); ok {
		return e.value, true, nil
	}
	return "", false, nil
}

func (m *MemoryRedis) SetEX(key string, ttlSeconds int, value string) error {
	if ttlSeconds <= 0 {
		return errors.New("invalid expire time")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.strings[key] = memRedisEntry{
		value:     value,
		expiresAt: time.Now().Add(time.Duration(ttlSeconds) * time.Second),
		ttl:       ttlSeconds,
	}
	m.writes++
	if m.writes >= memoryRedisSweepEvery || time.Since(m.lastSweep) >= memoryRedisSweepInterval {
		m.sweepLocked()
		m.writes = 0
		m.lastSweep = time.Now()
	}
	return nil
}

// sweepLocked drops expired string keys so entries that are never read again
// do not accumulate in a long-running process.
func (m *MemoryRedis) sweepLocked() {
	now := time.Now()
	for key, e := range m.strings {
		if !e.expiresAt.IsZero() && !now.Before(e.expiresAt) {
			delete(m.strings, key)
		}
	}
}

func (m *MemoryRedis) Del(keys ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, k := range keys {
		delete(m.strings, k)
		delete(m.hashes, k)
	}
	return nil
}

func (m *MemoryRedis) Exists(key string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.liveEntry(key); ok {
		return true, nil
	}
	_, ok := m.hashes[key]
	return ok, nil
}

func (m *MemoryRedis) Keys(pattern string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for k := range m.strings {
		if _, ok := m.liveEntry(k); ok && redisGlobMatch(pattern, k) {
			out = append(out, k)
		}
	}
	for k := range m.hashes {
		if redisGlobMatch(pattern, k) {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out, nil
}

// ScanEach implements RedisScanner for MemoryRedis.
func (m *MemoryRedis) ScanEach(match string, count int, fn func(keys []string) error) error {
	keys, err := m.Keys(match)
	if err != nil {
		return err
	}
	if count <= 0 {
		count = 500
	}
	for i := 0; i < len(keys); i += count {
		end := i + count
		if end > len(keys) {
			end = len(keys)
		}
		if err := fn(keys[i:end]); err != nil {
			return err
		}
	}
	return nil
}

func (m *MemoryRedis) HGet(key, field string) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	hash, ok := m.hashes[key]
	if !ok {
		return "", false, nil
	}
	v, ok := hash[field]
	return v, ok, nil
}

func (m *MemoryRedis) HExists(key, field string) (bool, error) {
	_, ok, err := m.HGet(key, field)
	return ok, err
}

func (m *MemoryRedis) HDel(key string, fields ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	hash, ok := m.hashes[key]
	if !ok {
		return nil
	}
	for _, f := range fields {
		delete(hash, f)
	}
	if len(hash) == 0 {
		delete(m.hashes, key)
	}
	return nil
}

func redisGlobMatch(pattern, s string) bool {
	ok, err := path.Match(pattern, s)
	return err == nil && ok
}
