package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DefaultTTL is the default local cache lifetime for remote platform exports.
const DefaultTTL = 45 * time.Second

func disabled() bool {
	v := strings.TrimSpace(os.Getenv("DOCSYNC_NO_CACHE"))
	return v == "1" || strings.EqualFold(v, "true")
}

func cachePath(platform, key string) string {
	sum := sha256.Sum256([]byte(key))
	name := fmt.Sprintf("%s-%s.json", platform, hex.EncodeToString(sum[:12]))
	return filepath.Join(os.TempDir(), "docsync-cache", name)
}

// Load returns cached bytes if fresh.
func Load(platform, key string, ttl time.Duration) ([]byte, bool) {
	if ttl <= 0 || disabled() {
		return nil, false
	}
	p := cachePath(platform, key)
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

// Save writes data to the cache atomically.
func Save(platform, key string, data []byte) {
	if len(data) == 0 || disabled() {
		return
	}
	target := cachePath(platform, key)
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, platform+"-*.tmp")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	_, wErr := tmp.Write(data)
	cErr := tmp.Close()
	if wErr != nil || cErr != nil {
		_ = os.Remove(tmpName)
		return
	}
	if err := os.Rename(tmpName, target); err != nil {
		_ = os.Remove(tmpName)
	}
}

// Invalidate removes cached entry for platform/key.
func Invalidate(platform, key string) {
	_ = os.Remove(cachePath(platform, key))
}