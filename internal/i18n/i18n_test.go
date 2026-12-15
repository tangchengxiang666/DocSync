package i18n

import (
	"strings"
	"testing"
)

func TestParseAndResolve(t *testing.T) {
	t.Setenv("DOCSYNC_LANG", "")
	l, err := Resolve("zh")
	if err != nil || l != LangZH {
		t.Fatalf("expected zh, got %q err=%v", l, err)
	}
	l, err = Resolve("en-US")
	if err != nil || l != LangEN {
		t.Fatalf("expected en, got %q err=%v", l, err)
	}
	if _, err := Resolve("fr"); err == nil {
		t.Fatal("expected error for unsupported language")
	}

	t.Setenv("DOCSYNC_LANG", "zh-CN")
	l, err = Resolve("")
	if err != nil || l != LangZH {
		t.Fatalf("expected env zh, got %q err=%v", l, err)
	}
	l, err = Resolve("en")
	if err != nil || l != LangEN {
		t.Fatalf("explicit should override env, got %q", l)
	}
}

func TestTranslationParity(t *testing.T) {
	for k := range messages[LangEN] {
		if messages[LangZH][k] == "" {
			t.Errorf("missing zh translation for key %q", k)
		}
	}
	gotZH := T(LangZH, "report.header", 4, 3, 1, 1, 1)
	if !strings.Contains(gotZH, "DocSync 漂移报告") {
		t.Fatalf("unexpected zh header: %s", gotZH)
	}
	gotEN := T(LangEN, "report.header", 4, 3, 1, 1, 1)
	if !strings.Contains(gotEN, "DocSync Report") {
		t.Fatalf("unexpected en header: %s", gotEN)
	}
}
