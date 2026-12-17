package gitdiff

import (
	"archive/tar"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
)

const worktreeRef = "WORKTREE"

// IsWorktreeRef reports whether ref denotes the live working tree.
func IsWorktreeRef(ref string) bool {
	return strings.EqualFold(strings.TrimSpace(ref), worktreeRef)
}

// RepoRoot returns the git toplevel for dir (dir may be inside the repo).
func RepoRoot(dir string) (string, error) {
	dir = filepath.Clean(dir)
	return gitOutput(dir, "rev-parse", "--show-toplevel")
}

// VerifyRef ensures ref resolves to a tree object.
func VerifyRef(repoRoot, ref string) error {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return fmt.Errorf("empty git ref")
	}
	if IsWorktreeRef(ref) {
		return nil
	}
	if _, err := normalizeBaseRef(ref); err != nil {
		return err
	}
	_, err := gitOutput(repoRoot, "rev-parse", "--verify", ref+"^{tree}")
	return err
}

// ResolveMergeBase returns the merge-base of two refs.
func ResolveMergeBase(repoRoot, a, b string) (string, error) {
	if _, err := normalizeBaseRef(a); err != nil {
		return "", fmt.Errorf("invalid base ref: %w", err)
	}
	if _, err := normalizeBaseRef(b); err != nil {
		return "", fmt.Errorf("invalid head ref: %w", err)
	}
	return gitOutput(repoRoot, "merge-base", a, b)
}

// TreeSHA resolves a ref to its tree object SHA.
func TreeSHA(repoRoot, ref string) (string, error) {
	if IsWorktreeRef(ref) {
		return gitOutput(repoRoot, "rev-parse", "HEAD^{tree}")
	}
	if err := VerifyRef(repoRoot, ref); err != nil {
		return "", err
	}
	return gitOutput(repoRoot, "rev-parse", ref+"^{tree}")
}

// PathExistsInRef reports whether slashRelPath exists at ref (file or tree).
func PathExistsInRef(repoRoot, ref, slashRelPath string) bool {
	if IsWorktreeRef(ref) {
		full := filepath.Join(repoRoot, filepath.FromSlash(slashRelPath))
		if info, err := os.Stat(full); err == nil {
			return !info.IsDir() || hasSupportedSource(full)
		}
		return false
	}
	if _, err := normalizeBaseRef(ref); err != nil {
		return false
	}
	slashRelPath = strings.TrimPrefix(strings.ReplaceAll(filepath.ToSlash(slashRelPath), "\\", "/"), "/")
	if slashRelPath == "" || slashRelPath == "." {
		return true
	}
	obj := ref + ":" + slashRelPath
	cmd := exec.Command("git", "-C", repoRoot, "-c", "core.quotepath=false", "cat-file", "-e", obj)
	cmd.Env = os.Environ()
	return cmd.Run() == nil
}

func hasSupportedSource(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.IsDir() {
			if hasSupportedSource(filepath.Join(dir, e.Name())) {
				return true
			}
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		switch ext {
		case ".java", ".kt", ".go", ".py", ".ts", ".js", ".mjs", ".cjs", ".cs":
			return true
		}
	}
	return false
}

// ExtractRefTree exports ref (or worktree at repoRoot+relSubPath) into a temp directory.
func ExtractRefTree(repoOrSubDir, ref, relSubPath string) (extractedDir string, existsInRef bool, cleanup func(), err error) {
	nop := func() {}
	ref = strings.TrimSpace(ref)
	repoRoot, err := RepoRoot(repoOrSubDir)
	if err != nil {
		return "", false, nop, err
	}
	slashRel := slashRelFromRepo(repoRoot, repoOrSubDir, relSubPath)
	if IsWorktreeRef(ref) {
		src := filepath.Join(repoRoot, filepath.FromSlash(slashRel))
		if info, err := os.Stat(src); err != nil || (info.IsDir() && !hasSupportedSource(src)) {
			return "", false, nop, nil
		}
		return repoRoot, true, nop, nil
	}
	if err := VerifyRef(repoRoot, ref); err != nil {
		return "", false, nop, err
	}
	existsInRef = PathExistsInRef(repoRoot, ref, slashRel)
	if !existsInRef {
		return "", false, nop, nil
	}
	tmp, err := os.MkdirTemp("", "docsync-diff-*")
	if err != nil {
		return "", false, nop, err
	}
	cleanup = func() { os.RemoveAll(tmp) }
	if err := extractArchive(repoRoot, ref, slashRel, tmp); err != nil {
		cleanup()
		return "", false, nop, err
	}
	return tmp, true, cleanup, nil
}

func slashRelFromRepo(repoRoot, repoOrSubDir, relSubPath string) string {
	if relSubPath != "" {
		return strings.TrimPrefix(strings.ReplaceAll(filepath.ToSlash(relSubPath), "\\", "/"), "/")
	}
	repoOrSubDir = filepath.Clean(repoOrSubDir)
	repoRoot = filepath.Clean(repoRoot)
	if repoOrSubDir == repoRoot {
		return "."
	}
	rel, err := filepath.Rel(repoRoot, repoOrSubDir)
	if err != nil {
		return "."
	}
	return strings.ReplaceAll(filepath.ToSlash(rel), "\\", "/")
}

func extractArchive(repoRoot, ref, slashRelSrc, destRoot string) error {
	archiveFile, err := os.CreateTemp("", "docsync-archive-*.tar")
	if err != nil {
		return err
	}
	archivePath := archiveFile.Name()
	_ = archiveFile.Close()
	defer os.Remove(archivePath)

	args := []string{"-C", repoRoot, "-c", "core.quotepath=false", "archive", "--format=tar", "-o", archivePath, ref}
	if slashRelSrc != "" && slashRelSrc != "." {
		args = append(args, "--", slashRelSrc)
	}
	var stderrBuf strings.Builder
	cmd := exec.Command("git", args...)
	cmd.Env = os.Environ()
	cmd.Stderr = &stderrBuf
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git archive: %w: %s", err, strings.TrimSpace(stderrBuf.String()))
	}
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	return untarArchive(filepath.Clean(destRoot), f)
}

func untarArchive(destRoot string, r io.Reader) error {
	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag == tar.TypeSymlink || hdr.Typeflag == tar.TypeLink {
			continue
		}
		name := filepath.Clean(filepath.FromSlash(hdr.Name))
		target := filepath.Join(destRoot, name)
		if strings.HasPrefix(hdr.Name, "/") || strings.HasPrefix(hdr.Name, "\\") ||
			filepath.IsAbs(name) || filepath.VolumeName(name) != "" ||
			name == ".." || strings.HasPrefix(name, ".."+string(filepath.Separator)) ||
			!pathInside(destRoot, target) {
			return fmt.Errorf("tar slip blocked: %s", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(hdr.Mode)&0o777)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				return err
			}
			out.Close()
		}
	}
	return nil
}

func pathInside(base, target string) bool {
	base = filepath.Clean(base)
	target = filepath.Clean(target)
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// ParseRevArg parses a positional rev argument into base and head refs.
// Syntax: base..head, base...head, or single base (head = WORKTREE).
func ParseRevArg(arg string) (base, head string, err error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return "", "", nil
	}
	if strings.Contains(arg, "...") {
		parts := strings.SplitN(arg, "...", 2)
		base = strings.TrimSpace(parts[0])
		head = strings.TrimSpace(parts[1])
		if head == "" {
			head = "HEAD"
		}
		return base, head, nil
	}
	if strings.Contains(arg, "..") {
		parts := strings.SplitN(arg, "..", 2)
		base = strings.TrimSpace(parts[0])
		head = strings.TrimSpace(parts[1])
		if head == "" {
			head = "HEAD"
		}
		return base, head, nil
	}
	return arg, worktreeRef, nil
}

// ResolveThreeDotBase replaces base with merge-base(base, head) for three-dot semantics.
func ResolveThreeDotBase(repoRoot, base, head string) (string, error) {
	if strings.EqualFold(head, worktreeRef) {
		head = "HEAD"
	}
	return ResolveMergeBase(repoRoot, base, head)
}

// JoinExtractedSrc returns the directory under extracted root that corresponds to slashRel.
func JoinExtractedSrc(extractedRoot, slashRel string) string {
	if slashRel == "" || slashRel == "." {
		return extractedRoot
	}
	return filepath.Join(extractedRoot, filepath.FromSlash(slashRel))
}

// EnsureSlashPath normalizes a path for git archive/cat-file.
func EnsureSlashPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return "."
	}
	return strings.TrimPrefix(path.Clean(strings.ReplaceAll(filepath.ToSlash(p), "\\", "/")), "/")
}