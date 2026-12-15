package runner

import (
	"fmt"
	"strings"
	"time"

	"github.com/docsync/docsync/internal/adapter/apifox"
	"github.com/docsync/docsync/internal/adapter/openapi"
	"github.com/docsync/docsync/internal/adapter/url"
	"github.com/docsync/docsync/internal/diff"
	"github.com/docsync/docsync/internal/gitdiff"
	"github.com/docsync/docsync/internal/ir"
	"github.com/docsync/docsync/internal/parser/springboot"
	"github.com/docsync/docsync/internal/patch"
)

// DocSource selects exactly one OpenAPI document origin.
type DocSource struct {
	SpecFile          string
	SpecURL           string
	SpecHeaders       map[string]string
	ApifoxProjectID   string
	ApifoxToken       string
	ApifoxBaseURL     string
}

// ScanOptions configures source parsing.
type ScanOptions struct {
	Src          string
	GitDiffBase  string
	GitStaged    bool
}

// LoadDoc loads the OpenAPI contract from the configured source.
func LoadDoc(src DocSource) (*ir.Contract, error) {
	n := 0
	if src.SpecFile != "" {
		n++
	}
	if src.SpecURL != "" {
		n++
	}
	if src.ApifoxProjectID != "" {
		n++
	}
	if n != 1 {
		return nil, fmt.Errorf("exactly one of spec file, spec url, or apifox project must be set")
	}
	if src.SpecFile != "" {
		return openapi.NewLoader(src.SpecFile).Load()
	}
	if src.SpecURL != "" {
		return (&url.URLAdapter{
			URL:     src.SpecURL,
			Headers: src.SpecHeaders,
			Timeout: 30 * time.Second,
		}).Load()
	}
	return (&apifox.Client{
		ProjectID:  src.ApifoxProjectID,
		Token:      src.ApifoxToken,
		BaseURL:    src.ApifoxBaseURL,
	}).Load()
}

// ParseCode parses Java sources, optionally in git incremental mode.
func ParseCode(opts ScanOptions) (*ir.Contract, bool, error) {
	parser := springboot.New()
	if opts.GitDiffBase == "" && !opts.GitStaged {
		c, err := parser.Parse(opts.Src)
		return c, false, err
	}
	changed, err := gitdiff.ChangedFiles(opts.Src, gitdiff.Options{
		BaseRef: opts.GitDiffBase,
		Staged:  opts.GitStaged,
	})
	if err != nil {
		return nil, false, err
	}
	c, err := parser.ParseChanged(opts.Src, changed)
	return c, true, err
}

// Compare runs drift detection.
func Compare(code, doc *ir.Contract, scoped bool) *diff.Report {
	if scoped {
		return diff.CompareScoped(code, doc)
	}
	return diff.Compare(code, doc)
}

// Patch generates an OpenAPI patch for drifted endpoints.
func Patch(code, doc *ir.Contract, scoped bool, po patch.Options) ([]byte, *patch.PatchSummary, error) {
	rep := Compare(code, doc, scoped)
	return patch.Generate(code, rep, po)
}

// ParseSpecHeaders parses KEY:VALUE header pairs.
func ParseSpecHeaders(values []string) (map[string]string, error) {
	if len(values) == 0 {
		return nil, nil
	}
	out := map[string]string{}
	for _, v := range values {
		i := strings.IndexByte(v, ':')
		if i <= 0 {
			return nil, fmt.Errorf("invalid spec header %q, want Key:Value", v)
		}
		key := strings.TrimSpace(v[:i])
		if key == "" {
			return nil, fmt.Errorf("empty header key in %q", v)
		}
		out[key] = strings.TrimSpace(v[i+1:])
	}
	return out, nil
}

// EndpointKey labels an endpoint for filters.
func EndpointKey(ep ir.Endpoint) string {
	return ep.Method + " " + ep.Path
}