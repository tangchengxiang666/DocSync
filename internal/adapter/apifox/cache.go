package apifox

import (
	"fmt"
	"time"

	"github.com/tangchengxiang666/DocSync/internal/adapter/cache"
)

// DefaultCacheTTL is the default local cache lifetime for exported Apifox OpenAPI documents.
const DefaultCacheTTL = cache.DefaultTTL

func apifoxCacheKey(baseURL, projectID string, moduleID int) string {
	return fmt.Sprintf("apifox|%s|%s|%d", baseURL, projectID, moduleID)
}

func loadApifoxCache(baseURL, projectID string, moduleID int, ttl time.Duration) ([]byte, bool) {
	return cache.Load("apifox-export", apifoxCacheKey(baseURL, projectID, moduleID), ttl)
}

func saveApifoxCache(baseURL, projectID string, moduleID int, oas []byte) {
	cache.Save("apifox-export", apifoxCacheKey(baseURL, projectID, moduleID), oas)
}

// InvalidateCache removes cached Apifox export files after a write operation.
func InvalidateCache(baseURL, projectID string, moduleID int) {
	cache.Invalidate("apifox-export", apifoxCacheKey(baseURL, projectID, moduleID))
	if moduleID != 0 {
		cache.Invalidate("apifox-export", apifoxCacheKey(baseURL, projectID, 0))
	}
}