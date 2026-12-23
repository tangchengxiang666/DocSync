package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/gitdiff"
	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser"
)

// RevisionOptions selects a pair of Git snapshots, or a snapshot and the working tree.
type RevisionOptions struct {
	Src, Lang  string
	Files      []string
	Base, Head string
	ThreeDot   bool
}

// DiffRevisions compares snapshots without checking out a branch or changing the index.
func DiffRevisions(opts RevisionOptions, cmpOpts diff.CompareOptions, rules diff.FilterRules) (*diff.Report, error) {
	lang := opts.Lang
	startDir := opts.Src
	if startDir == "" {
		startDir = "."
	}
	repoRoot, err := gitdiff.RepoRoot(startDir)
	if err != nil {
		return nil, fmt.Errorf("not a git repository (use --base-dir and --head-dir to compare directories outside git): %w", err)
	}
	base := opts.Base
	head := opts.Head
	if base == "" && head == "" {
		return nil, fmt.Errorf("missing git ref: use positional argument or --base")
	}
	if base == "" {
		return nil, fmt.Errorf("--base ref is required")
	}
	if head == "" {
		head = "WORKTREE"
	}
	if opts.ThreeDot {
		merged, err := gitdiff.ResolveThreeDotBase(repoRoot, base, head)
		if err != nil {
			return nil, fmt.Errorf("invalid git ref for three-dot diff: %w", err)
		}
		base = merged
	}
	if err := gitdiff.VerifyRef(repoRoot, base); err != nil {
		return nil, fmt.Errorf("invalid base ref %q: %w", base, err)
	}
	if err := gitdiff.VerifyRef(repoRoot, head); err != nil {
		return nil, fmt.Errorf("invalid head ref %q: %w", head, err)
	}
	slashRel := gitdiff.EnsureSlashPath(relSrcInRepo(repoRoot, startDir))
	if !gitdiff.IsWorktreeRef(base) && !gitdiff.IsWorktreeRef(head) {
		bTree, _ := gitdiff.TreeSHA(repoRoot, base)
		hTree, _ := gitdiff.TreeSHA(repoRoot, head)
		if bTree != "" && bTree == hTree {
			pair, err := loadGitPair(repoRoot, startDir, slashRel, head, head, lang, opts.Files)
			if err != nil {
				return nil, err
			}
			rep := DiffSources(pair, cmpOpts, rules, base, head)
			rep.DriftedEndpoints = 0
			rep.Endpoints = nil
			rep.BreakingCount = 0
			rep.WarningCount = 0
			rep.ZombieCount = 0
			return rep, nil
		}
	}
	pair, err := loadGitPair(repoRoot, startDir, slashRel, base, head, lang, opts.Files)
	if err != nil {
		return nil, err
	}
	return DiffSources(pair, cmpOpts, rules, base, displayHead(head)), nil
}

func displayHead(head string) string {
	if gitdiff.IsWorktreeRef(head) {
		return "WORKTREE"
	}
	return head
}

func relSrcInRepo(repoRoot, src string) string {
	src = filepath.Clean(absPath(src))
	repoRoot = filepath.Clean(repoRoot)
	if src == repoRoot {
		return "."
	}
	rel, err := filepath.Rel(repoRoot, src)
	if err != nil {
		return "."
	}
	return rel
}

func loadGitPair(repoRoot, srcDir, slashRel, baseRef, headRef, lang string, files []string) (*SourcePair, error) {
	baseExtracted, baseOK, baseClean, err := gitdiff.ExtractRefTree(srcDir, baseRef, slashRel)
	if err != nil {
		return nil, err
	}
	headExtracted, headOK, headClean, err := gitdiff.ExtractRefTree(srcDir, headRef, slashRel)
	if err != nil {
		baseClean()
		return nil, err
	}
	defer baseClean()
	defer headClean()

	if !baseOK && !headOK {
		return nil, fmt.Errorf("source path %q not found in either revision", slashRel)
	}

	var baseDir, headDir string
	if baseOK {
		baseDir = gitdiff.JoinExtractedSrc(baseExtracted, slashRel)
	}
	if headOK {
		headDir = gitdiff.JoinExtractedSrc(headExtracted, slashRel)
	}

	logicalSrc := gitdiff.JoinExtractedSrc(repoRoot, slashRel)
	pair, err := loadSnapshotPair(logicalSrc, baseDir, headDir, lang, files)
	if err != nil {
		return nil, err
	}
	// Archive directories are removed before returning. Report the source path
	// within the caller's project so clients can locate the referenced file.
	if headOK && !gitdiff.IsWorktreeRef(headRef) {
		for i := range pair.Head.Endpoints {
			ep := &pair.Head.Endpoints[i]
			if rel, ok := relWithinBase(headDir, ep.SourceFile); ok {
				ep.SourceFile = filepath.Join(logicalSrc, rel)
			}
		}
	}
	return pair, nil
}

// A filtered file may have been added or deleted. Resolve it independently
// on each side, and never fall back to scanning the whole opposite tree.
func loadSnapshotPair(logicalSrc, baseDir, headDir, lang string, files []string) (*SourcePair, error) {
	relFiles, err := resolveRelFilesUnderSrc(logicalSrc, files)
	if err != nil {
		return nil, err
	}
	baseFiles, err := filterExistingSideFiles(baseDir, relFiles)
	if err != nil {
		return nil, err
	}
	headFiles, err := filterExistingSideFiles(headDir, relFiles)
	if err != nil {
		return nil, err
	}
	filtered := len(files) > 0
	if filtered && len(baseFiles) == 0 && len(headFiles) == 0 {
		return nil, fmt.Errorf("--file %q not found in either revision", strings.Join(files, ", "))
	}
	if lang == "auto" {
		for _, dir := range []string{headDir, baseDir} {
			if dir == "" {
				continue
			}
			if detected, err := parser.Detect(dir); err == nil {
				lang = detected
				break
			}
		}
	}
	parse := func(dir string, selected []string) (*ir.Contract, error) {
		if dir == "" || (filtered && len(selected) == 0) {
			return &ir.Contract{}, nil
		}
		c, _, err := ParseCode(ScanOptions{Src: dir, Lang: lang, Files: selected, AllowEmptyFiles: filtered})
		return c, err
	}
	base, err := parse(baseDir, baseFiles)
	if err != nil {
		return nil, fmt.Errorf("parse base: %w", err)
	}
	head, err := parse(headDir, headFiles)
	if err != nil {
		return nil, fmt.Errorf("parse head: %w", err)
	}
	return &SourcePair{Base: base, Head: head}, nil
}

func resolveRelFilesUnderSrc(logicalSrc string, files []string) ([]string, error) {
	if len(files) == 0 {
		return nil, nil
	}
	logicalSrc = filepath.Clean(absPath(logicalSrc))
	out := make([]string, 0, len(files))
	for _, raw := range files {
		rel, err := resolveRelFileUnderSrc(logicalSrc, raw)
		if err != nil {
			return nil, err
		}
		out = append(out, rel)
	}
	return out, nil
}

func resolveRelFileUnderSrc(logicalSrc, raw string) (string, error) {
	f := strings.TrimSpace(raw)
	if f == "" {
		return "", fmt.Errorf("empty --file path")
	}
	if filepath.IsAbs(f) {
		cleanF := filepath.Clean(f)
		if info, err := os.Stat(cleanF); err == nil && info.IsDir() {
			return "", fmt.Errorf("--file %q is a directory", f)
		}
		if rel, ok := relWithinBase(logicalSrc, cleanF); ok {
			return rel, nil
		}
		return "", fmt.Errorf("--file %q is outside source directory %q", f, logicalSrc)
	}
	if info, err := os.Stat(f); err == nil {
		if info.IsDir() {
			return "", fmt.Errorf("--file %q is a directory", f)
		}
		if rel, ok := relWithinBase(logicalSrc, filepath.Clean(absPath(f))); ok {
			return rel, nil
		}
	}
	if rel, ok := relWithinBase(logicalSrc, filepath.Clean(absPath(f))); ok {
		return rel, nil
	}
	joined := filepath.Clean(filepath.Join(logicalSrc, f))
	if info, err := os.Stat(joined); err == nil && info.IsDir() {
		return "", fmt.Errorf("--file %q is a directory", joined)
	}
	if rel, ok := relWithinBase(logicalSrc, joined); ok {
		return rel, nil
	}
	return "", fmt.Errorf("--file %q is outside source directory %q", f, logicalSrc)
}

func relWithinBase(base, target string) (string, bool) {
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == "." || rel == ".." || filepath.IsAbs(rel) {
		return "", false
	}
	if strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

func filterExistingSideFiles(sideDir string, relFiles []string) ([]string, error) {
	if sideDir == "" || len(relFiles) == 0 {
		return nil, nil
	}
	sideDir = filepath.Clean(absPath(sideDir))
	var out []string
	for _, rel := range relFiles {
		candidate := filepath.Join(sideDir, rel)
		info, err := os.Stat(candidate)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		if info.IsDir() {
			return nil, fmt.Errorf("--file %q is a directory", rel)
		}
		out = append(out, candidate)
	}
	return out, nil
}

func absPath(p string) string {
	a, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return a
}

// DiffDirectories compares two source trees outside or inside a Git repository.
func DiffDirectories(base, head, lang string, files []string, opts diff.CompareOptions, rules diff.FilterRules) (*diff.Report, error) {
	base, head = absPath(base), absPath(head)
	var pair *SourcePair
	var err error
	if len(files) > 0 {
		for _, dir := range []string{base, head} {
			if info, e := os.Stat(dir); e != nil || !info.IsDir() {
				return nil, fmt.Errorf("expected a source directory: %q", dir)
			}
		}
		pair, err = loadSnapshotPair(head, base, head, lang, files)
	} else {
		pair, err = LoadCodePair(base, head, lang, nil)
	}
	if err != nil {
		return nil, err
	}
	return DiffSources(pair, opts, rules, base, head), nil
}
