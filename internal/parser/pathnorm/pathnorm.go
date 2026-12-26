package pathnorm

import (
	"path/filepath"
	"runtime"
	"strings"
)

// AbsNorm returns a clean absolute path, resolving symlinks when possible.
func AbsNorm(path string) (string, error) {
	p, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if ep, err := filepath.EvalSymlinks(p); err == nil {
		p = ep
	}
	return filepath.Clean(p), nil
}

// FileUnderDir reports whether file is inside srcDir (Windows paths case-insensitive).
func FileUnderDir(srcDir, file string) bool {
	src := srcDir
	f := file
	if runtime.GOOS == "windows" {
		src = strings.ToLower(src)
		f = strings.ToLower(f)
	}
	rel, err := filepath.Rel(src, f)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// FileKey returns a canonical path key (lowercase on Windows).
func FileKey(path string) string {
	p, err := AbsNorm(path)
	if err != nil {
		p = filepath.Clean(path)
	}
	if runtime.GOOS == "windows" {
		return strings.ToLower(p)
	}
	return p
}

// ChangedFile accepts both paths from Git and names relative to the source
// root. Preserve a working-directory-relative path already under srcDir.
func ChangedFile(srcDir, file string) (string, error) {
	path, err := AbsNorm(file)
	if err != nil || filepath.IsAbs(file) || FileUnderDir(srcDir, path) {
		return path, err
	}
	return AbsNorm(filepath.Join(srcDir, file))
}

// DirtySet builds a set of normalized changed file keys under srcDir.
func DirtySet(srcDir string, changedFiles []string, suffix string) (map[string]bool, error) {
	srcDir, err := AbsNorm(srcDir)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, f := range changedFiles {
		af, err := ChangedFile(srcDir, f)
		if err != nil {
			continue
		}
		if suffix != "" && !strings.HasSuffix(strings.ToLower(af), strings.ToLower(suffix)) {
			continue
		}
		if !FileUnderDir(srcDir, af) {
			continue
		}
		out[FileKey(af)] = true
	}
	return out, nil
}

// MatchChangedFiles maps absolute or source-relative changes back to the
// original file names used by the parser's route graph.
func MatchChangedFiles(srcDir string, files, changed []string) map[string]bool {
	keys := make(map[string]bool, len(changed))
	for _, f := range changed {
		if !filepath.IsAbs(f) {
			f = filepath.Join(srcDir, f)
		}
		keys[FileKey(f)] = true
	}
	matches := map[string]bool{}
	for _, f := range files {
		if keys[FileKey(f)] {
			matches[f] = true
		}
	}
	return matches
}

// FilterChanged keeps changed files under srcDir with the given suffix (e.g. ".go").
func FilterChanged(srcDir string, changedFiles []string, suffix string) ([]string, error) {
	set, err := DirtySet(srcDir, changedFiles, suffix)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	return out, nil
}
