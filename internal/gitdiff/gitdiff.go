package gitdiff

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// Options configures changed file discovery.
type Options struct {
	BaseRef string
	Staged  bool
}

// ChangedFiles returns normalized absolute paths of changed files in the repo.
func ChangedFiles(repoDir string, opts Options) ([]string, error) {
	baseRef, err := normalizeBaseRef(opts.BaseRef)
	if err != nil {
		return nil, err
	}
	repoDir = filepath.Clean(repoDir)
	root, err := gitOutput(repoDir, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, fmt.Errorf("git repo: %w", err)
	}
	root = filepath.Clean(root)

	set := map[string]bool{}
	add := func(paths []string) {
		for _, p := range paths {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			abs := p
			if !filepath.IsAbs(abs) {
				abs = filepath.Join(root, p)
			}
			abs = filepath.Clean(abs)
			set[abs] = true
		}
	}

	if opts.Staged {
		out, err := gitOutput(root, "diff", "--name-only", "--cached", "--diff-filter=ACMRT", "--")
		if err != nil {
			return nil, err
		}
		add(splitLines(out))
	} else if baseRef != "" {
		out, err := gitOutput(root, "diff", "--name-only", "--diff-filter=ACMRT", baseRef+"...HEAD", "--")
		if err != nil {
			return nil, err
		}
		add(splitLines(out))
		out, err = gitOutput(root, "diff", "--name-only", "--diff-filter=ACMRT", "HEAD", "--")
		if err != nil {
			return nil, err
		}
		add(splitLines(out))
		out, err = gitOutput(root, "ls-files", "--others", "--exclude-standard")
		if err != nil {
			return nil, err
		}
		add(splitLines(out))
	}

	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out, nil
}

func normalizeBaseRef(ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", nil
	}
	if strings.HasPrefix(ref, "-") {
		return "", fmt.Errorf("invalid base ref %q", ref)
	}
	if strings.ContainsAny(ref, " \t\n\r") {
		return "", fmt.Errorf("invalid base ref %q", ref)
	}
	return ref, nil
}

func gitOutput(dir string, args ...string) (string, error) {
	gitArgs := append([]string{"-C", dir, "-c", "core.quotepath=false"}, args...)
	cmd := exec.Command("git", gitArgs...)
	cmd.Env = os.Environ()
	b, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s: %s", strings.Join(args, " "), strings.TrimSpace(string(b)))
	}
	return strings.TrimSpace(string(b)), nil
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}