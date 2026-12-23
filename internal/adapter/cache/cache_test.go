package cache

import (
	"testing"
	"time"
)

func TestCacheHitExpireDisable(t *testing.T) {
	t.Setenv("DOCSYNC_NO_CACHE", "")
	platform := "testplat"
	key := "k1|v2"
	defer Invalidate(platform, key)

	if _, ok := Load(platform, key, time.Second); ok {
		t.Fatal("expected miss")
	}
	Save(platform, key, []byte(`{"ok":true}`))
	data, ok := Load(platform, key, 30*time.Second)
	if !ok || string(data) != `{"ok":true}` {
		t.Fatalf("cache hit failed: ok=%v data=%q", ok, data)
	}
	if _, ok := Load(platform, key, time.Nanosecond); ok {
		t.Fatal("expected expired")
	}

	t.Setenv("DOCSYNC_NO_CACHE", "true")
	Save(platform, key, []byte(`x`))
	if _, ok := Load(platform, key, time.Minute); ok {
		t.Fatal("expected disabled")
	}
}

func TestInvalidate(t *testing.T) {
	t.Setenv("DOCSYNC_NO_CACHE", "")
	platform := "inv"
	key := "abc"
	Save(platform, key, []byte("1"))
	Invalidate(platform, key)
	if _, ok := Load(platform, key, time.Minute); ok {
		t.Fatal("expected invalidated")
	}
}