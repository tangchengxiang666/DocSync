package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/tangchengxiang666/DocSync/internal/adapter/apifox"
	"github.com/tangchengxiang666/DocSync/internal/adapter/apipost"
	"github.com/tangchengxiang666/DocSync/internal/adapter/openapi"
	"github.com/tangchengxiang666/DocSync/internal/adapter/postman"
	"github.com/tangchengxiang666/DocSync/internal/adapter/url"
	"github.com/tangchengxiang666/DocSync/internal/adapter/yapi"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/gitdiff"
	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser"
	"github.com/tangchengxiang666/DocSync/internal/patch"
)

// DocSource selects exactly one OpenAPI document origin.
type DocSource struct {
	SpecFile        string
	SpecURL         string
	SpecHeaders     map[string]string
	ApifoxProjectID string
	ApifoxModuleID  int
	ApifoxToken     string
	ApifoxBaseURL   string
	PostmanCollection string
	PostmanAPIKey     string
	PostmanBaseURL    string
	PostmanWorkspace  string
	YApiURL           string
	YApiToken         string
	YApiProject       int
	YApiCat           string
	ApiPostProject    string
	ApiPostToken      string
	ApiPostURL        string
	CacheTTL        time.Duration
}

// ScanOptions configures source parsing.
type ScanOptions struct {
	Src             string
	Lang            string
	GitDiffBase     string
	GitStaged       bool
	Files           []string
	AllowEmptyFiles bool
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
	if src.PostmanCollection != "" {
		n++
	}
	if src.YApiURL != "" {
		n++
	}
	if src.ApiPostProject != "" {
		n++
	}
	if n != 1 {
		return nil, fmt.Errorf("exactly one document source must be set (spec, spec url, apifox, postman, yapi, or apipost)")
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
	if src.ApifoxProjectID != "" {
		return (&apifox.Client{
			ProjectID: src.ApifoxProjectID,
			ModuleID:  src.ApifoxModuleID,
			Token:     src.ApifoxToken,
			BaseURL:   src.ApifoxBaseURL,
			CacheTTL:  src.CacheTTL,
		}).Load()
	}
	if src.PostmanCollection != "" {
		return (&postman.Client{
			Collection: src.PostmanCollection,
			APIKey:     src.PostmanAPIKey,
			BaseURL:    src.PostmanBaseURL,
			Workspace:  src.PostmanWorkspace,
			CacheTTL:   src.CacheTTL,
		}).Load()
	}
	if src.YApiURL != "" {
		return (&yapi.Client{
			BaseURL:   src.YApiURL,
			Token:     src.YApiToken,
			ProjectID: src.YApiProject,
			Cat:       src.YApiCat,
			CacheTTL:  src.CacheTTL,
		}).Load()
	}
	return (&apipost.Client{
		ProjectID: src.ApiPostProject,
		Token:     src.ApiPostToken,
		BaseURL:   src.ApiPostURL,
		CacheTTL:  src.CacheTTL,
	}).Load()
}

// LoadCodeAndDoc parses source code and loads the OpenAPI document concurrently.
func LoadCodeAndDoc(scanOpts ScanOptions, docSrc DocSource) (*ir.Contract, *ir.Contract, bool, error) {
	var (
		code    *ir.Contract
		scoped  bool
		codeErr error
		doc     *ir.Contract
		docErr  error
		wg      sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		code, scoped, codeErr = ParseCode(scanOpts)
	}()
	go func() {
		defer wg.Done()
		doc, docErr = LoadDoc(docSrc)
	}()
	wg.Wait()

	if codeErr != nil {
		return nil, nil, false, fmt.Errorf("parse source: %w", codeErr)
	}
	if docErr != nil {
		return nil, nil, false, fmt.Errorf("load spec: %w", docErr)
	}
	return code, doc, scoped, nil
}

// ParseCode parses sources, optionally in git incremental or targeted file mode.
func ParseCode(opts ScanOptions) (*ir.Contract, bool, error) {
	p, _, err := parser.Resolve(opts.Lang, opts.Src)
	if err != nil {
		return nil, false, err
	}
	if len(opts.Files) > 0 {
		resolvedFiles, err := resolveInputFiles(opts.Src, opts.Files)
		if err != nil {
			return nil, false, err
		}
		inc, ok := p.(parser.IncrementalParser)
		if !ok {
			c, err := p.Parse(opts.Src)
			return c, false, err
		}
		c, err := inc.ParseChanged(opts.Src, resolvedFiles)
		if err != nil {
			return nil, true, err
		}
		if len(c.Endpoints) == 0 {
			if opts.AllowEmptyFiles {
				return &ir.Contract{}, true, nil
			}
			return nil, true, fmt.Errorf("--file matched 0 endpoints in --src %q (check that the file is a controller/router inside --src)", opts.Src)
		}
		return c, true, nil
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
	return CompareWithOptions(code, doc, diff.CompareOptions{Scoped: scoped}, rules)
}

// CompareWithOptions runs diff with explicit CompareOptions and applies filter rules.
func CompareWithOptions(code, doc *ir.Contract, opts diff.CompareOptions, rules diff.FilterRules) *diff.Report {
	rep := diff.CompareWithOptions(code, doc, opts)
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
	return PatchWithOptions(code, doc, diff.CompareOptions{Scoped: scoped}, rules, po)
}

// PatchWithOptions generates patch using explicit CompareOptions and filter rules.
func PatchWithOptions(code, doc *ir.Contract, opts diff.CompareOptions, rules diff.FilterRules, po patch.Options) ([]byte, *patch.PatchSummary, error) {
	rep := CompareWithOptions(code, doc, opts, rules)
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

// resolveInputFiles validates --file inputs against both cwd and --src so missing paths fail loudly.
func resolveInputFiles(srcDir string, files []string) ([]string, error) {
	out := make([]string, 0, len(files))
	for _, raw := range files {
		f := strings.TrimSpace(raw)
		if f == "" {
			continue
		}
		if info, err := os.Stat(f); err == nil {
			if info.IsDir() {
				return nil, fmt.Errorf("--file %q is a directory, expected a source file", f)
			}
			if abs, err := filepath.Abs(f); err == nil {
				out = append(out, abs)
			} else {
				out = append(out, f)
			}
			continue
		}
		if srcDir != "" && !filepath.IsAbs(f) {
			joined := filepath.Join(srcDir, f)
			if info, err := os.Stat(joined); err == nil {
				if info.IsDir() {
					return nil, fmt.Errorf("--file %q is a directory, expected a source file", f)
				}
				if abs, err := filepath.Abs(joined); err == nil {
					out = append(out, abs)
				} else {
					out = append(out, joined)
				}
				continue
			}
		}
		return nil, fmt.Errorf("--file %q not found (checked relative to current directory and --src %q)", f, srcDir)
	}
	return out, nil
}

// EndpointKey labels an endpoint for filters.
func EndpointKey(ep ir.Endpoint) string {
	return ep.Method + " " + ep.Path
}

// SourcePair holds parsed contracts from base and head revisions.
type SourcePair struct {
	Base *ir.Contract
	Head *ir.Contract
}

// LoadCodePair parses source trees at baseDir and headDir concurrently.
func LoadCodePair(baseDir, headDir, lang string, files []string) (*SourcePair, error) {
	var (
		base, head *ir.Contract
		baseErr    error
		headErr    error
		wg         sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		base, _, baseErr = ParseCode(ScanOptions{Src: baseDir, Lang: lang, Files: files})
	}()
	go func() {
		defer wg.Done()
		head, _, headErr = ParseCode(ScanOptions{Src: headDir, Lang: lang, Files: files})
	}()
	wg.Wait()
	if baseErr != nil {
		return nil, fmt.Errorf("parse base: %w", baseErr)
	}
	if headErr != nil {
		return nil, fmt.Errorf("parse head: %w", headErr)
	}
	if base == nil {
		base = &ir.Contract{}
	}
	if head == nil {
		head = &ir.Contract{}
	}
	return &SourcePair{Base: base, Head: head}, nil
}

// DiffSources compares head vs base contracts (source-to-source mode).
func DiffSources(pair *SourcePair, cmpOpts diff.CompareOptions, rules diff.FilterRules, baseRef, headRef string) *diff.Report {
	cmpOpts.SourceToSource = true
	rep := CompareWithOptions(pair.Head, pair.Base, cmpOpts, rules)
	rep.Mode = "source"
	rep.BaseRef = baseRef
	rep.HeadRef = headRef
	return rep
}