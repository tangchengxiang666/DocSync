package springboot

import (
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

const astCacheVersion = 5

type astCacheEntry struct {
	ModTimeUnixNano int64
	Size            int64
	Types           []*TypeDecl
}

type astCacheFile struct {
	Version int
	Entries map[string]astCacheEntry
}

func astCacheDisabled() bool {
	v := strings.TrimSpace(os.Getenv("DOCSYNC_NO_CACHE"))
	return v == "1" || strings.EqualFold(v, "true")
}

func astCachePath(srcDir string) string {
	abs, err := filepath.Abs(srcDir)
	if err != nil {
		abs = srcDir
	}
	sum := sha256.Sum256([]byte(filepath.Clean(abs)))
	name := "springboot-ast-" + hex.EncodeToString(sum[:12]) + ".gob"
	return filepath.Join(os.TempDir(), "docsync-cache", name)
}

func loadASTCache(srcDir string) map[string]astCacheEntry {
	if astCacheDisabled() {
		return map[string]astCacheEntry{}
	}
	f, err := os.Open(astCachePath(srcDir))
	if err != nil {
		return map[string]astCacheEntry{}
	}
	defer f.Close()

	var cf astCacheFile
	if err := gob.NewDecoder(f).Decode(&cf); err != nil || cf.Version != astCacheVersion || cf.Entries == nil {
		return map[string]astCacheEntry{}
	}
	return cf.Entries
}

func saveASTCache(srcDir string, entries map[string]astCacheEntry) {
	if astCacheDisabled() || len(entries) == 0 {
		return
	}
	target := astCachePath(srcDir)
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, "ast-*.tmp")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	enc := gob.NewEncoder(tmp)
	err = enc.Encode(astCacheFile{
		Version: astCacheVersion,
		Entries: entries,
	})
	closeErr := tmp.Close()
	if err != nil || closeErr != nil {
		_ = os.Remove(tmpName)
		return
	}
	if err := os.Rename(tmpName, target); err != nil {
		_ = os.Remove(tmpName)
	}
}
