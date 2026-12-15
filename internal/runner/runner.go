package runner

import (
	"fmt"
	"strings"
	"time"

	"github.com/tangchengxiang666/DocSync/internal/adapter/apifox"
	"github.com/tangchengxiang666/DocSync/internal/adapter/openapi"
	"github.com/tangchengxiang666/DocSync/internal/adapter/url"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/gitdiff"
	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser"
	"github.com/tangchengxiang666/DocSync/internal/patch"
)

// DocSource selects exactly one OpenAPI document origin.
type DocSource struct {
	SpecFile          string
	SpecURL           string
	SpecHeaders       map[string]string
	ApifoxProjectID   string
	ApifoxModuleID    int
	ApifoxToken       string
	ApifoxBaseURL     string
}

// ScanOptions configures source parsing.
type ScanOptions struct {
	Src          string
	Lang         string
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
		ProjectID: src.ApifoxProjectID,
		ModuleID:  src.ApifoxModuleID,
		Token:     src.ApifoxToken,
		BaseURL:   src.ApifoxBaseURL,
	}).Load()
}

// ParseCode parses sources, optionally in git incremental mode.
func ParseCode(opts ScanOptions) (*ir.Contract, bool, error) {
	p, _, err := parser.Resolve(opts.Lang, opts.Src)
	if err != nil {
		return nil, false, err
	}
	if opts.GitDiffBase == "" && !opts.GitStaged {
		c, err := p.Parse(opts.Src)
		return c, false, err
	}
	changed, err := gitdiff.ChangedFiles(opts.Src, gitdiff.Options{
		BaseRef: opts.GitDiffBase,
		Staged:  opts.GitStaged,
	})
	if err != nil {
		return nil, false, err
	}
	inc, ok := p.(parser.IncrementalParser)
	if !ok {
		c, err := p.Parse(opts.Src)
		return c, false, err
	}
	c, err := inc.ParseChanged(opts.Src, changed)
	return c, true, err
}

// Compare runs drift detection and applies optional filter rules.
func Compare(code, doc *ir.Contract, scoped bool) *diff.Report {
	return CompareWithRules(code, doc, scoped, diff.FilterRules{})
}

// CompareWithRules runs diff and applies filter rules.
func CompareWithRules(code, doc *ir.Contract, scoped bool, rules diff.FilterRules) *diff.Report {
	var rep *diff.Report
	if scoped {
		rep = diff.CompareScoped(code, doc)
	} else {
		rep = diff.Compare(code, doc)
	}
	if rules.IsZero() {
		return rep
	}
	return diff.ApplyRules(rep, rules)
}

// Patch generates an OpenAPI patch for drifted endpoints.
func Patch(code, doc *ir.Contract, scoped bool, po patch.Options) ([]byte, *patch.PatchSummary, error) {
	rep := Compare(code, doc, scoped)
	if po.ExistingDoc == nil {
		po.ExistingDoc = doc
	}
	return patch.Generate(code, rep, po)
}

// PatchWithRules generates patch using filter rules.
func PatchWithRules(code, doc *ir.Contract, scoped bool, rules diff.FilterRules, po patch.Options) ([]byte, *patch.PatchSummary, error) {
	rep := CompareWithRules(code, doc, scoped, rules)
	if po.ExistingDoc == nil {
		po.ExistingDoc = doc
	}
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