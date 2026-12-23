package mcp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/adapter/postman"
	"github.com/tangchengxiang666/DocSync/internal/config"
	"github.com/tangchengxiang666/DocSync/internal/parser"
	"github.com/tangchengxiang666/DocSync/internal/runner"
	"gopkg.in/yaml.v3"
)

// Only return whitelisted diagnostics. Configuration and remote URLs can
// contain credentials and must never be copied into the result or its errors.
type projectInspection struct {
	ProjectDir          string   `json:"projectDir"`
	Src                 string   `json:"src"`
	Parser              string   `json:"parser"`
	ConfigPath          string   `json:"configPath,omitempty"`
	Spec                string   `json:"spec,omitempty"`
	PostmanCollection   string   `json:"postmanCollection,omitempty"`
	ConfiguredPlatforms []string `json:"configuredPlatforms"`
	MissingEnv          []string `json:"missingEnv"`
	RecommendedConfig   string   `json:"recommendedConfig"`
	Warnings            []string `json:"warnings"`
}

func inspectProject(dir, cfgPath string) (*toolResult, error) {
	if dir == "" && cfgPath != "" {
		dir = filepath.Dir(cfgPath)
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if stat, err := os.Stat(root); err != nil || !stat.IsDir() {
		return nil, fmt.Errorf("src must be an existing project directory")
	}
	info := projectInspection{
		ProjectDir: root, ConfiguredPlatforms: []string{}, MissingEnv: []string{}, Warnings: []string{},
	}
	if cfgPath == "" {
		cfgPath, err = config.Discover(root)
	} else {
		cfgPath, err = filepath.Abs(cfgPath)
	}
	if err != nil {
		return nil, err
	}
	cfg := &config.Config{}
	if cfgPath != "" {
		info.ConfigPath = cfgPath
		loaded, err := config.Load(cfgPath)
		if err != nil {
			info.Warnings = append(info.Warnings, "Cannot load config. Check file access, YAML syntax and supported keys. Use environment variables for credentials.")
		} else {
			cfg = loaded
		}
	}
	info.detectSource(cfg)
	info.detectDocuments(cfg)
	suggested := map[string]string{"src": info.Src, "parser": info.Parser}
	// A minimal template is safe to share even when a remote source is configured.
	switch {
	case len(info.ConfiguredPlatforms) > 1:
		info.Warnings = append(info.Warnings, "Multiple sources configured. Select one document source for comparison.")
	case cfg.SpecURL != "":
		suggested["spec_url"] = "https://example.com/openapi.json"
	case cfg.ApifoxProject != "":
		suggested["apifox_project"] = "YOUR_PROJECT_ID"
	case cfg.YApiURL != "":
		suggested["yapi_url"] = "https://yapi.example.com"
	case cfg.ApiPostProject != "":
		suggested["apipost_project"] = "YOUR_PROJECT_ID"
	case cfg.PostmanCollection != "" && !postman.IsLocalCollectionPath(cfg.PostmanCollection, cfg.BaseDir):
		suggested["postman_collection"] = "YOUR_COLLECTION_UID"
	case cfg.PostmanCollection != "" && info.PostmanCollection != "":
		suggested["postman_collection"] = info.PostmanCollection
	case info.Spec != "":
		suggested["spec"] = info.Spec
	case info.PostmanCollection != "":
		suggested["postman_collection"] = info.PostmanCollection
	default:
		info.Warnings = append(info.Warnings, "No document found. Use export_openapi to generate one from source.")
	}
	data, err := yaml.Marshal(suggested)
	if err != nil {
		return nil, err
	}
	info.RecommendedConfig = string(data)
	return jsonResult(info)
}

func (p *projectInspection) detectSource(cfg *config.Config) {
	if cfg.Src != "" {
		if detected, err := parser.Detect(cfg.Src); err == nil {
			p.Src, p.Parser = cfg.Src, detected
		} else {
			p.Warnings = append(p.Warnings, "Configured src is unavailable or contains no supported source files.")
		}
	}
	if p.Src == "" {
		rel, detected := runner.DetectProjectSource(p.ProjectDir)
		p.Src, p.Parser = filepath.Join(p.ProjectDir, rel), detected
	}
	if p.Parser == "" {
		p.Parser = "auto"
		p.Warnings = append(p.Warnings, "No supported framework detected.")
	}
	if cfg.Parser != "" && !strings.EqualFold(strings.TrimSpace(cfg.Parser), "auto") {
		if _, name, err := parser.Resolve(cfg.Parser, p.Src); err == nil {
			if p.Parser != "auto" && name != p.Parser {
				p.Warnings = append(p.Warnings, "Configured parser differs from detected framework: "+p.Parser)
			}
			p.Parser = name
		}
	}
}

func (p *projectInspection) detectDocuments(cfg *config.Config) {
	localFile := func(configured, discovered string) string {
		if configured != "" {
			if st, err := os.Stat(configured); err == nil && st.Mode().IsRegular() {
				return configured
			}
			p.Warnings = append(p.Warnings, "A configured local document is missing or unreadable.")
		}
		if discovered != "" {
			return filepath.Join(p.ProjectDir, discovered)
		}
		return ""
	}
	localPostman := postman.IsLocalCollectionPath(cfg.PostmanCollection, cfg.BaseDir)
	collection := ""
	if localPostman {
		collection = cfg.PostmanCollection
	}
	p.Spec = localFile(cfg.Spec, runner.DetectSpecFile(p.ProjectDir))
	p.PostmanCollection = localFile(collection, runner.DetectPostmanCollection(p.ProjectDir))
	for _, platform := range []struct {
		name       string
		configured bool
		env        string
	}{
		{"spec", cfg.Spec != "", ""},
		{"spec_url", cfg.SpecURL != "", ""},
		{"apifox", cfg.ApifoxProject != "", "APIFOX_ACCESS_TOKEN"},
		{"postman", cfg.PostmanCollection != "", "POSTMAN_API_KEY"},
		{"yapi", cfg.YApiURL != "", "YAPI_TOKEN"},
		{"apipost", cfg.ApiPostProject != "", "APIPOST_TOKEN"},
	} {
		if !platform.configured {
			continue
		}
		p.ConfiguredPlatforms = append(p.ConfiguredPlatforms, platform.name)
		if platform.env == "" || (platform.name == "postman" && localPostman) ||
			(platform.name == "apifox" && strings.TrimSpace(os.Getenv("APIFOX_TOKEN")) != "") {
			continue
		}
		if strings.TrimSpace(os.Getenv(platform.env)) == "" {
			p.MissingEnv = append(p.MissingEnv, platform.env)
		}
	}
}
