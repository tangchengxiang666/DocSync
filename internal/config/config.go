package config

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/adapter/postman"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"gopkg.in/yaml.v3"
)

// Config is the .docsyncrc.yaml schema.
type Config struct {
	Parser        string `yaml:"parser"`
	Src           string `yaml:"src"`
	Spec          string `yaml:"spec"`
	SpecURL       string `yaml:"spec_url"`
	ApifoxProject           string `yaml:"apifox_project"`
	ApifoxBaseURL           string `yaml:"apifox_base_url"`
	ApifoxModuleID          int    `yaml:"apifox_module_id"`
	ApifoxTargetFolder      int    `yaml:"apifox_target_folder"`
	ApifoxOverwriteBehavior string `yaml:"apifox_overwrite_behavior"`
	PostmanCollection       string `yaml:"postman_collection"`
	PostmanBaseURL          string `yaml:"postman_base_url"`
	PostmanWorkspace        string `yaml:"postman_workspace"`
	PostmanTargetFolder     string `yaml:"postman_target_folder"`
	YApiURL                 string `yaml:"yapi_url"`
	YApiProject             int    `yaml:"yapi_project"`
	YApiCat                 string `yaml:"yapi_cat"`
	YApiMerge               string `yaml:"yapi_merge"`
	ApiPostProject          string `yaml:"apipost_project"`
	ApiPostURL              string `yaml:"apipost_url"`
	ApiPostTargetFolder     string `yaml:"apipost_target_folder"`
	ApiPostOverwriteBehavior string `yaml:"apipost_overwrite_behavior"`
	Format             string `yaml:"format"`
	FailOn             string `yaml:"fail_on"`
	UILang             string `yaml:"ui_lang"`
	CheckDescriptions  bool   `yaml:"check_descriptions"`
	Rules              Rules  `yaml:"rules"`

	BaseDir string `yaml:"-"`
}

// Rules holds drift filter rules.
type Rules struct {
	IgnorePaths       []string          `yaml:"ignore_paths"`
	IgnoreEndpoints   []string          `yaml:"ignore_endpoints"`
	IgnoreFields      []string          `yaml:"ignore_fields"`
	IgnoreZombies     bool              `yaml:"ignore_zombies"`
	SeverityOverrides map[string]string `yaml:"severity_overrides"`
}

var validParsers = map[string]bool{
	"auto": true, "spring-boot": true, "springboot": true, "java": true, "kotlin": true, "kt": true,
	"gin": true, "go": true,
	"fastapi": true, "python": true, "py": true,
	"flask": true,
	"django": true, "drf": true,
	"aspnet": true, "csharp": true, "cs": true, "asp.net": true,
	"nestjs": true, "nest": true, "ts": true, "typescript": true,
	"express": true, "js": true, "javascript": true,
}

var validFailOn = map[string]bool{"breaking": true, "warning": true, "none": true}
var validFormat = map[string]bool{"text": true, "markdown": true, "json": true}
var validSeverity = map[string]bool{"breaking": true, "warning": true, "ignore": true}
var validUILang = map[string]bool{"auto": true, "zh": true, "zh-cn": true, "en": true, "en-us": true}
var validYApiMerge = map[string]bool{"good": true, "normal": true, "merge": true}

var validOverwriteBehaviors = map[string]bool{
	"OVERWRITE_EXISTING": true,
	"AUTO_MERGE":         true,
	"KEEP_EXISTING":      true,
	"CREATE_NEW":         true,
}

var validChangeTypes = map[string]bool{
	"added": true, "removed": true, "type_changed": true, "required_changed": true,
	"missing_in_doc": true, "missing_in_code": true, "path_param_name": true,
	"description_changed": true,
}

// Load parses and validates a YAML config file.
func Load(path string) (*Config, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, err
	}
	var c Config
	if len(strings.TrimSpace(string(data))) > 0 {
		dec := yaml.NewDecoder(strings.NewReader(string(data)))
		dec.KnownFields(true)
		if err := dec.Decode(&c); err != nil && err != io.EOF {
			return nil, wrapConfigDecodeError(err)
		}
	}
	c.BaseDir = filepath.Dir(abs)
	if err := c.validate(); err != nil {
		return nil, err
	}
	c.resolveRelativePaths()
	return &c, nil
}

func (c *Config) validate() error {
	if c.Parser != "" {
		p := strings.ToLower(strings.TrimSpace(c.Parser))
		if !validParsers[p] {
			return fmt.Errorf("invalid parser %q", c.Parser)
		}
	}
	if c.Format != "" && !validFormat[c.Format] {
		return fmt.Errorf("invalid format %q", c.Format)
	}
	if c.FailOn != "" && !validFailOn[c.FailOn] {
		return fmt.Errorf("invalid fail_on %q", c.FailOn)
	}
	if c.UILang != "" {
		ul := strings.ToLower(strings.TrimSpace(c.UILang))
		if !validUILang[ul] {
			return fmt.Errorf("invalid ui_lang %q", c.UILang)
		}
	}
	if c.ApifoxOverwriteBehavior != "" {
		ob := strings.ToUpper(strings.TrimSpace(c.ApifoxOverwriteBehavior))
		if !validOverwriteBehaviors[ob] {
			return fmt.Errorf("invalid apifox_overwrite_behavior %q (supported: OVERWRITE_EXISTING, AUTO_MERGE, KEEP_EXISTING, CREATE_NEW)", c.ApifoxOverwriteBehavior)
		}
	}
	if c.YApiMerge != "" {
		m := strings.ToLower(strings.TrimSpace(c.YApiMerge))
		if !validYApiMerge[m] {
			return fmt.Errorf("invalid yapi_merge %q (supported: good, normal, merge)", c.YApiMerge)
		}
	}
	if c.ApiPostOverwriteBehavior != "" {
		ob := strings.ToUpper(strings.TrimSpace(c.ApiPostOverwriteBehavior))
		if !validOverwriteBehaviors[ob] {
			return fmt.Errorf("invalid apipost_overwrite_behavior %q", c.ApiPostOverwriteBehavior)
		}
	}
	for k, v := range c.Rules.SeverityOverrides {
		if !validChangeTypes[k] {
			return fmt.Errorf("invalid severity_overrides key %q", k)
		}
		if !validSeverity[v] {
			return fmt.Errorf("invalid severity_overrides value %q for %q", v, k)
		}
	}
	return nil
}

func (c *Config) resolveRelativePaths() {
	if c.Src != "" && !filepath.IsAbs(c.Src) {
		c.Src = filepath.Clean(filepath.Join(c.BaseDir, c.Src))
	}
	if c.Spec != "" && !filepath.IsAbs(c.Spec) {
		c.Spec = filepath.Clean(filepath.Join(c.BaseDir, c.Spec))
	}
	if c.PostmanCollection != "" && !filepath.IsAbs(c.PostmanCollection) {
		if postman.IsLocalCollectionPath(c.PostmanCollection, c.BaseDir) {
			c.PostmanCollection = filepath.Clean(filepath.Join(c.BaseDir, c.PostmanCollection))
		}
	}
}

func wrapConfigDecodeError(err error) error {
	msg := err.Error()
	lower := strings.ToLower(msg)
	if strings.Contains(lower, "token") || strings.Contains(lower, "api_key") || strings.Contains(lower, "apikey") {
		msg += "\nfor security, pass API tokens via environment variables (APIFOX_ACCESS_TOKEN, POSTMAN_API_KEY, YAPI_TOKEN, APIPOST_TOKEN) instead of .docsyncrc.yaml"
	}
	return fmt.Errorf("parse config: %s", msg)
}

// Discover walks up from startDir looking for a config file.
func Discover(startDir string) (string, error) {
	dir, err := filepath.Abs(startDir)
	if err != nil {
		return "", err
	}
	for {
		for _, name := range []string{".docsyncrc.yaml", ".docsyncrc.yml"} {
			p := filepath.Join(dir, name)
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				return p, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil
		}
		dir = parent
	}
}

// ToFilterRules converts config rules for the diff package.
func (r Rules) ToFilterRules() diff.FilterRules {
	return diff.FilterRules{
		IgnorePaths:       append([]string(nil), r.IgnorePaths...),
		IgnoreEndpoints:   append([]string(nil), r.IgnoreEndpoints...),
		IgnoreFields:      append([]string(nil), r.IgnoreFields...),
		IgnoreZombies:     r.IgnoreZombies,
		SeverityOverrides: cloneStringMap(r.SeverityOverrides),
	}
}

// LoadIgnoreFile parses a line-based ignore rules file.
func LoadIgnoreFile(path string) (Rules, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Rules{}, err
	}
	var r Rules
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "/") {
			r.IgnorePaths = append(r.IgnorePaths, line)
			continue
		}
		parts := strings.Fields(line)
		if len(parts) >= 2 {
			method := strings.ToUpper(parts[0])
			switch method {
			case "GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS":
				r.IgnoreEndpoints = append(r.IgnoreEndpoints, line)
				continue
			}
		}
		r.IgnoreFields = append(r.IgnoreFields, line)
	}
	return r, nil
}

// MergeRules combines YAML rules with an optional ignore file path.
func MergeRules(base Rules, ignoreFile string) (Rules, error) {
	if ignoreFile == "" {
		return base, nil
	}
	ext, err := LoadIgnoreFile(ignoreFile)
	if err != nil {
		return Rules{}, err
	}
	out := base
	out.IgnorePaths = append(append([]string(nil), base.IgnorePaths...), ext.IgnorePaths...)
	out.IgnoreEndpoints = append(append([]string(nil), base.IgnoreEndpoints...), ext.IgnoreEndpoints...)
	out.IgnoreFields = append(append([]string(nil), base.IgnoreFields...), ext.IgnoreFields...)
	if len(base.SeverityOverrides) > 0 || len(ext.SeverityOverrides) > 0 {
		out.SeverityOverrides = cloneStringMap(base.SeverityOverrides)
		if out.SeverityOverrides == nil {
			out.SeverityOverrides = map[string]string{}
		}
		for k, v := range ext.SeverityOverrides {
			out.SeverityOverrides[k] = v
		}
	}
	return out, nil
}

func cloneStringMap(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}