package url

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tangchengxiang666/DocSync/internal/adapter/httputil"
	"github.com/tangchengxiang666/DocSync/internal/adapter/openapi"
	"github.com/tangchengxiang666/DocSync/internal/ir"
)

const maxResponseBody = httputil.MaxResponseBody

// URLAdapter loads OpenAPI from a remote HTTP(S) URL.
type URLAdapter struct {
	URL     string
	Headers map[string]string
	Timeout time.Duration
	Client  *http.Client
}

func (a *URLAdapter) Load() (*ir.Contract, error) {
	u, err := url.Parse(a.URL)
	if err != nil {
		return nil, fmt.Errorf("invalid spec URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("unsupported url scheme %q", u.Scheme)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("invalid url: missing host")
	}

	client := a.Client
	if client == nil {
		timeout := a.Timeout
		if timeout == 0 {
			timeout = httputil.DefaultTimeout
		}
		client = &http.Client{Timeout: timeout}
	}

	req, err := http.NewRequest(http.MethodGet, a.URL, nil)
	if err != nil {
		return nil, fmt.Errorf("invalid spec URL")
	}
	for k, v := range a.Headers {
		req.Header.Set(k, v)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch spec: %w", httputil.RequestError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("fetch spec: http %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBody+1))
	if err != nil {
		return nil, fmt.Errorf("read spec body: %w", err)
	}
	if len(data) > maxResponseBody {
		return nil, fmt.Errorf("spec response exceeds %d bytes", maxResponseBody)
	}

	isJSON := detectJSON(data, resp.Header.Get("Content-Type"), u.Path)
	return openapi.LoadBytes(data, isJSON)
}

func detectJSON(data []byte, contentType, rawURL string) bool {
	ct := strings.ToLower(contentType)
	if strings.Contains(ct, "json") {
		return true
	}
	if strings.Contains(ct, "yaml") || strings.Contains(ct, "yml") {
		return false
	}
	lower := strings.ToLower(rawURL)
	if strings.HasSuffix(lower, ".json") {
		return true
	}
	if strings.HasSuffix(lower, ".yaml") || strings.HasSuffix(lower, ".yml") {
		return false
	}
	trimmed := bytes.TrimSpace(data)
	return len(trimmed) > 0 && trimmed[0] == '{'
}
