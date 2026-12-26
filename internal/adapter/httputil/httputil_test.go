package httputil

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestQueryRedactionWithUnicodeAndMultipleURLs(t *testing.T) {
	const msg = "İK 中文 ?ToKeN=fixture&x=1\t?ACCESS_TOKEN=sample&api-key=test&signature=abc"
	const want = "İK 中文 ?ToKeN=[REDACTED]&x=1\t?ACCESS_TOKEN=[REDACTED]&api-key=[REDACTED]&signature=[REDACTED]"
	if got := RedactSecrets(msg); got != want || RedactSecrets(got) != got {
		t.Fatalf("redacted: %q", got)
	}
}

func TestHTTPErrorRedactsBeforeTruncating(t *testing.T) {
	const secret = "fixture-credential"
	for _, size := range []int{MaxErrorBodyRunes - 8, maxErrorBytes - 8} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, strings.Repeat("x", size)+secret)
		}))
		req, err := http.NewRequest(http.MethodGet, srv.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		client := &Client{}
		_, err = client.DoRequest(context.Background(), req, secret)
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), "fixture") {
			t.Fatalf("unexpected diagnostic: %v", err)
		}
		if client.HTTP != nil {
			t.Fatal("shared zero-value client mutated")
		}
	}
}

func TestRequestErrorHidesURL(t *testing.T) {
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded, errors.New("fixture")} {
		err := RequestError(&url.Error{Op: "Post", URL: "https://example.invalid/fixture?custom=fixture", Err: cause})
		if strings.Contains(err.Error(), "fixture") {
			t.Fatalf("unsafe diagnostic: %v", err)
		}
		if cause == context.Canceled || cause == context.DeadlineExceeded {
			if !errors.Is(err, cause) {
				t.Fatalf("lost cause: %v", err)
			}
		}
	}
}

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
