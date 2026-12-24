package httputil

import (
	"errors"
	"net/url"
	"strings"
	"testing"
)

func TestRedactSecretsURLQuery(t *testing.T) {
	u, _ := url.Parse("https://yapi.example.com/api/project/get?token=secret-token-123")
	err := &url.Error{Op: "Get", URL: u.String(), Err: errors.New("connection refused")}
	msg := RedactSecrets(err.Error(), "secret-token-123")
	if strings.Contains(msg, "secret-token-123") {
		t.Fatalf("token leaked: %s", msg)
	}
	if !strings.Contains(msg, "[REDACTED]") {
		t.Fatalf("expected redaction: %s", msg)
	}
}

func TestTruncateRunes(t *testing.T) {
	got := TruncateRunes("你好世界", 2)
	if got != "你好" {
		t.Fatalf("got %q", got)
	}
}

func TestRedactSecretsQueryEscaped(t *testing.T) {
	sec := "s3cret&value"
	escaped := url.QueryEscape(sec)
	msg := RedactSecrets("?token="+escaped+")", sec)
	if strings.Contains(msg, escaped) || strings.Contains(msg, sec) {
		t.Fatalf("secret leaked: %s", msg)
	}
}

func TestRedactionDoesNotDuplicateBrackets(t *testing.T) {
	for _, value := range []string{"hello", "a%2Bb", "[REDACTED]", "prefix-hello-rest"} {
		msg := "GET https://example.invalid/?token=" + value + "&api_key=hello)"
		for i := 0; i < 2; i++ {
			msg = RedactSecrets(msg, "hello", "a+b")
			if msg != "GET https://example.invalid/?token=[REDACTED]&api_key=[REDACTED])" {
				t.Errorf("unexpected result %q", msg)
			}
		}
	}
}
