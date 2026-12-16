package apifox

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DefaultCacheTTL is the default local cache lifetime for exported Apifox OpenAPI documents.
const DefaultCacheTTL = 45 * time.Second

func apifoxCacheDisabled() bool {
	v := strings.TrimSpace(os.Getenv("DOCSYNC_NO_CACHE"))
	return v == "1" || strings.EqualFold(v, "true")
}

func apifoxCachePath(baseURL, projectID string, moduleID int) string {
	key := fmt.Sprintf("%s|%s|%d", strings.TrimRight(baseURL, "/"), projectID, moduleID)
	sum := sha256.Sum256([]byte(key))
	name := "apifox-export-" + hex.EncodeToString(sum[:12]) + ".json"
	return filepath.Join(os.TempDir(), "docsync-cache", name)
}

func loadApifoxCache(baseURL, projectID string, moduleID int, ttl time.Duration) ([]byte, bool) {
	if ttl <= 0 || apifoxCacheDisabled() {
		return nil, false
	}
	p := apifoxCachePath(baseURL, projectID, moduleID)
	info, err := os.Stat(p)
	if err != nil || info.IsDir() {
		return nil, false
	}
	if time.Since(info.ModTime()) > ttl {
		return nil, false
	}
	data, err := os.ReadFile(p)
	if err != nil || len(data) == 0 {
		return nil, false
	}
	return data, true
}

func saveApifoxCache(baseURL, projectID string, moduleID int, oas []byte) {
	if len(oas) == 0 || apifoxCacheDisabled() {
		return
	}
	target := apifoxCachePath(baseURL, projectID, moduleID)
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, "apifox-*.tmp")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	_, wErr := tmp.Write(oas)
	cErr := tmp.Close()
	if wErr != nil || cErr != nil {
		_ = os.Remove(tmpName)
		return
	}
	if err := os.Rename(tmpName, target); err != nil {
		_ = os.Remove(tmpName)
	}
}

// InvalidateCache removes cached Apifox export files after a write operation.
func InvalidateCache(baseURL, projectID string, moduleID int) {
	_ = os.Remove(apifoxCachePath(baseURL, projectID, moduleID))
	if moduleID != 0 {
		_ = os.Remove(apifoxCachePath(baseURL, projectID, 0))
	}
}
