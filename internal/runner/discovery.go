package runner

import (
	"os"
	"path/filepath"

	"github.com/tangchengxiang666/DocSync/internal/parser"
)

var candidateSrcDirs = []string{
	"src/main/java",
	"src",
	"internal",
	"app",
	".",
}

var candidateSpecFiles = []string{
	"openapi.yaml",
	"openapi.yml",
	"openapi.json",
	"docs/openapi.yaml",
	"docs/openapi.yml",
	"docs/openapi.json",
	"swagger.yaml",
	"swagger.yml",
	"swagger.json",
	"api/openapi.yaml",
	"api/openapi.json",
}

// DetectProjectSource finds the first recognized source root and its parser.
func DetectProjectSource(workDir string) (string, string) {
	for _, rel := range candidateSrcDirs {
		full := filepath.Join(workDir, filepath.FromSlash(rel))
		info, err := os.Stat(full)
		if err != nil || !info.IsDir() {
			continue
		}
		if detected, err := parser.Detect(full); err == nil && detected != "" {
			if rel == "." {
				return ".", detected
			}
			return "./" + rel, detected
		}
	}
	return "", ""
}

// DetectSpecFile looks for a local OpenAPI or Swagger document.
func DetectSpecFile(workDir string) string {
	for _, rel := range candidateSpecFiles {
		full := filepath.Join(workDir, filepath.FromSlash(rel))
		info, err := os.Stat(full)
		if err == nil && !info.IsDir() {
			return "./" + rel
		}
	}
	return ""
}

// DetectPostmanCollection locates a local collection in the project or docs directory.
func DetectPostmanCollection(workDir string) string {
	for _, root := range []string{".", "docs"} {
		pattern := filepath.Join(workDir, root, "*.postman_collection.json")
		matches, _ := filepath.Glob(pattern)
		if len(matches) > 0 {
			rel, err := filepath.Rel(workDir, matches[0])
			if err != nil {
				return matches[0]
			}
			return "./" + filepath.ToSlash(rel)
		}
	}
	return ""
}
