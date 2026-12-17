package patch

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// ApplyToSpecFile merges patchJSON into the OpenAPI file at specPath (atomic replace).
func ApplyToSpecFile(specPath string, patchJSON []byte) error {
	orig, err := os.ReadFile(specPath)
	if err != nil {
		return fmt.Errorf("read spec: %w", err)
	}
	ext := strings.ToLower(filepath.Ext(specPath))
	isJSON := ext == ".json"
	merged, err := MergeSpecBytes(orig, isJSON, patchJSON)
	if err != nil {
		return err
	}
	dir := filepath.Dir(specPath)
	tmp, err := os.CreateTemp(dir, ".docsync-spec-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	ok := false
	defer func() {
		_ = tmp.Close()
		if !ok {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(merged); err != nil {
		return fmt.Errorf("write temp spec: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, specPath); err != nil {
		return fmt.Errorf("replace spec: %w", err)
	}
	ok = true
	return nil
}

// MergeSpecBytes merges patch paths (by HTTP method) and components.schemas / Swagger definitions into orig.
func MergeSpecBytes(orig []byte, isJSON bool, patchJSON []byte) ([]byte, error) {
	origDoc, err := parseSpecMap(orig)
	if err != nil {
		return nil, fmt.Errorf("parse original spec: %w", err)
	}
	if isSwagger2(origDoc) {
		return nil, fmt.Errorf("patch --apply does not support Swagger 2.0 target documents; convert the spec to OpenAPI 3.0 first or export the patch without --apply")
	}
	patchDoc, err := parseSpecMap(patchJSON)
	if err != nil {
		return nil, fmt.Errorf("parse patch: %w", err)
	}
	mergeSpecMaps(origDoc, patchDoc)
	if isJSON {
		return json.MarshalIndent(origDoc, "", "  ")
	}
	out, err := yaml.Marshal(origDoc)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func isSwagger2(doc map[string]any) bool {
	sw, _ := doc["swagger"].(string)
	return strings.HasPrefix(strings.TrimSpace(sw), "2.")
}

func parseSpecMap(b []byte) (map[string]any, error) {
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err == nil && len(doc) > 0 {
		return doc, nil
	}
	doc = map[string]any{}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, err
	}
	return doc, nil
}

func mergeSpecMaps(orig, patch map[string]any) {
	mergePaths(orig, patch)
	if _, ok := orig["swagger"]; ok {
		mergeDefinitions(orig, patch)
		return
	}
	mergeComponentsSchemas(orig, patch)
}

func mergePaths(orig, patch map[string]any) {
	patchPaths, _ := patch["paths"].(map[string]any)
	if len(patchPaths) == 0 {
		return
	}
	origPaths, _ := orig["paths"].(map[string]any)
	if origPaths == nil {
		origPaths = map[string]any{}
		orig["paths"] = origPaths
	}
	for path, pItem := range patchPaths {
		pPath, _ := pItem.(map[string]any)
		if pPath == nil {
			continue
		}
		oItem, _ := origPaths[path].(map[string]any)
		if oItem == nil {
			oItem = map[string]any{}
			origPaths[path] = oItem
		}
		for method, op := range pPath {
			ml := strings.ToLower(strings.TrimSpace(method))
			if !isHTTPMethod(ml) {
				continue
			}
			if existing, ok := oItem[ml].(map[string]any); ok {
				if patchOp, ok2 := op.(map[string]any); ok2 {
					oItem[ml] = deepMergeMap(existing, patchOp)
					continue
				}
			}
			oItem[ml] = op
		}
	}
}

func isHTTPMethod(m string) bool {
	switch m {
	case "get", "post", "put", "patch", "delete", "head", "options", "trace":
		return true
	default:
		return false
	}
}

func mergeComponentsSchemas(orig, patch map[string]any) {
	patchComp, _ := patch["components"].(map[string]any)
	if patchComp == nil {
		return
	}
	patchSchemas, _ := patchComp["schemas"].(map[string]any)
	if len(patchSchemas) == 0 {
		return
	}
	origComp, _ := orig["components"].(map[string]any)
	if origComp == nil {
		origComp = map[string]any{}
		orig["components"] = origComp
	}
	origSchemas, _ := origComp["schemas"].(map[string]any)
	if origSchemas == nil {
		origSchemas = map[string]any{}
		origComp["schemas"] = origSchemas
	}
	for name, sch := range patchSchemas {
		if existing, ok := origSchemas[name].(map[string]any); ok {
			if patchSch, ok2 := sch.(map[string]any); ok2 {
				origSchemas[name] = deepMergeMap(existing, patchSch)
				continue
			}
		}
		origSchemas[name] = sch
	}
}

func mergeDefinitions(orig, patch map[string]any) {
	patchDefs, _ := patch["definitions"].(map[string]any)
	if len(patchDefs) == 0 {
		return
	}
	origDefs, _ := orig["definitions"].(map[string]any)
	if origDefs == nil {
		origDefs = map[string]any{}
		orig["definitions"] = origDefs
	}
	for name, sch := range patchDefs {
		if existing, ok := origDefs[name].(map[string]any); ok {
			if patchSch, ok2 := sch.(map[string]any); ok2 {
				origDefs[name] = deepMergeMap(existing, patchSch)
				continue
			}
		}
		origDefs[name] = sch
	}
}

func deepMergeMap(base, overlay map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range overlay {
		if bv, ok := out[k].(map[string]any); ok {
			if ov, ok2 := v.(map[string]any); ok2 {
				out[k] = deepMergeMap(bv, ov)
				continue
			}
		}
		out[k] = v
	}
	return out
}