package aetherupload

import "errors"

// RedisSavedPathGetKey builds "<group>_<hash>" and rejects unsafe hashes.
func RedisSavedPathGetKey(group, hash string) (string, error) {
	if !IsSafePathComponent(hash, false, 64) {
		return "", errInvalidOperation
	}
	return group + "_" + hash, nil
}

// RedisSavedPathGet reads the saved path for a record, preferring the new
// per-record key and falling back to the legacy single hash.
func RedisSavedPathGet(r Redis, key string) (string, error) {
	v, ok, err := r.Get(RedisKeyPrefix + key)
	if err != nil {
		return "", err
	}
	if ok {
		return v, nil
	}
	v, ok, err = r.HGet(LegacyRedisHashKey, key)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", errors.New("read error")
	}
	return v, nil
}

// RedisSavedPathExists reports whether a record exists in either layout.
func RedisSavedPathExists(r Redis, key string) (bool, error) {
	ok, err := r.Exists(RedisKeyPrefix + key)
	if err != nil {
		return false, err
	}
	if ok {
		return true, nil
	}
	return r.HExists(LegacyRedisHashKey, key)
}

// RedisSavedPathSet writes one record under its own key with its own TTL.
func RedisSavedPathSet(r Redis, key, savedPath string, ttlSeconds int) error {
	return r.SetEX(RedisKeyPrefix+key, ttlSeconds, savedPath)
}

// RedisSavedPathSetMulti writes several records in one go.
func RedisSavedPathSetMulti(r Redis, entries map[string]string, ttlSeconds int) error {
	for key, savedPath := range entries {
		if err := r.SetEX(RedisKeyPrefix+key, ttlSeconds, savedPath); err != nil {
			return err
		}
	}
	return nil
}

// RedisSavedPathDelete removes a record from both layouts (idempotent).
func RedisSavedPathDelete(r Redis, key string) error {
	if err := r.Del(RedisKeyPrefix + key); err != nil {
		return err
	}
	return r.HDel(LegacyRedisHashKey, key)
}

const redisDeleteBatchSize = 500

// RedisSavedPathDeleteAll clears the legacy hash and every prefixed record.
// Clients implementing RedisScanner use SCAN + batched DEL so Redis is not
// blocked by KEYS or a single huge DEL; others fall back to Keys().
func RedisSavedPathDeleteAll(r Redis) error {
	if err := r.Del(LegacyRedisHashKey); err != nil {
		return err
	}
	deleteBatch := func(keys []string) error {
		for start := 0; start < len(keys); start += redisDeleteBatchSize {
			end := start + redisDeleteBatchSize
			if end > len(keys) {
				end = len(keys)
			}
			if err := r.Del(keys[start:end]...); err != nil {
				return err
			}
		}
		return nil
	}
	if scanner, ok := r.(RedisScanner); ok {
		return scanner.ScanEach(RedisKeyPrefix+"*", redisDeleteBatchSize, deleteBatch)
	}
	keys, err := r.Keys(RedisKeyPrefix + "*")
	if err != nil {
		return err
	}
	return deleteBatch(keys)
}

func (s *Service) redisTTL() int {
	if s.cfg.ResourceRedisExpire > 0 {
		return s.cfg.ResourceRedisExpire
	}
	return DefaultRedisExpireSeconds
}

// DeleteRedisSavedPath removes the instant-completion record matching a saved path.
func (s *Service) DeleteRedisSavedPath(savedPath string) bool {
	params, err := DecodeSavedPath(savedPath)
	if err != nil {
		return false
	}
	hash := FilenameWithoutExtension(params.ResourceName)
	key, err := RedisSavedPathGetKey(params.Group, hash)
	if err != nil || s.cfg.Redis == nil {
		return false
	}
	return RedisSavedPathDelete(s.cfg.Redis, key) == nil
}

// GetResource resolves a saved path to a Resource.
func (s *Service) GetResource(savedPath string) (*Resource, bool) {
	params, err := DecodeSavedPath(savedPath)
	if err != nil {
		return nil, false
	}
	g, err := s.resolveGroup(params.Group)
	if err != nil {
		return nil, false
	}
	return newResource(g, params.GroupSubDir, params.ResourceName), true
}

// DeleteResource removes the file and its instant-completion record
// (idempotent when the file is already gone).
func (s *Service) DeleteResource(savedPath string) bool {
	params, err := DecodeSavedPath(savedPath)
	if err != nil {
		return false
	}
	g, err := s.resolveGroup(params.Group)
	if err != nil {
		return false
	}
	res := newResource(g, params.GroupSubDir, params.ResourceName)
	exists, err := res.Exists()
	if err != nil {
		return false
	}
	if exists {
		if err := res.Delete(); err != nil {
			return false
		}
	}
	s.DeleteRedisSavedPath(savedPath)
	return true
}

// DisplayLink returns the display route URL for a saved path.
func (s *Service) DisplayLink(savedPath string) string {
	return s.cfg.RouteDisplay + "/" + savedPath
}

// DownloadLink returns the download route URL for a saved path and new name.
func (s *Service) DownloadLink(savedPath, newName string) string {
	return s.cfg.RouteDownload + "/" + savedPath + "/" + newName
}
