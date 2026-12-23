package patch

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// ApplyToSpecFile merges patchJSON into the OpenAPI file at specPath (atomic replace).
// Preserves the original file permissions and, for YAML specs, preserves comments,
// key order, and 2-space indentation.
func ApplyToSpecFile(specPath string, patchJSON []byte) error {
	info, statErr := os.Stat(specPath)
	orig, err := os.ReadFile(specPath)
	if err != nil {
		return fmt.Errorf("read spec: %w", err)
	}
	ext := strings.ToLower(filepath.Ext(specPath))
	isJSON := ext == ".json"
	if ext == "" {
		trimmed := bytes.TrimSpace(orig)
		isJSON = len(trimmed) > 0 && trimmed[0] == '{'
	}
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
	if statErr == nil {
		_ = os.Chmod(tmpPath, info.Mode().Perm())
	}
	if err := os.Rename(tmpPath, specPath); err != nil {
		return fmt.Errorf("replace spec: %w", err)
	}
	ok = true
	return nil
}

// MergeSpecBytes merges patch paths (by HTTP method) and components.schemas into orig.
// For YAML targets, merges via yaml.Node AST so comments, key order, and 2-space indentation are preserved.
func MergeSpecBytes(orig []byte, isJSON bool, patchJSON []byte) ([]byte, error) {
	origDoc, err := parseSpecMap(orig)
	if err != nil {
		return nil, fmt.Errorf("parse original spec: %w", err)
	}
	if isSwagger2(origDoc) {
		return nil, fmt.Errorf("patch --apply does not support Swagger 2.0 target documents; convert the spec to OpenAPI 3.0 first or export the patch without --apply")
	}
	if isJSON {
		patchDoc, err := parseSpecMap(patchJSON)
		if err != nil {
			return nil, fmt.Errorf("parse patch: %w", err)
		}
		mergeSpecMaps(origDoc, patchDoc)
		return json.MarshalIndent(origDoc, "", "  ")
	}
	return mergeSpecYAML(orig, patchJSON)
}

func mergeSpecYAML(orig, patchJSON []byte) ([]byte, error) {
	var origNode yaml.Node
	if err := yaml.Unmarshal(orig, &origNode); err != nil {
		return nil, fmt.Errorf("parse original yaml: %w", err)
	}
	patchMap, err := parseSpecMap(patchJSON)
	if err != nil {
		return nil, fmt.Errorf("parse patch: %w", err)
	}
	patchYAML, err := yaml.Marshal(patchMap)
	if err != nil {
		return nil, fmt.Errorf("encode patch yaml: %w", err)
	}
	var patchNode yaml.Node
	if err := yaml.Unmarshal(patchYAML, &patchNode); err != nil {
		return nil, fmt.Errorf("parse patch yaml: %w", err)
	}
	origRoot := unwrapDocumentNode(&origNode)
	patchRoot := unwrapDocumentNode(&patchNode)
	if origRoot == nil || origRoot.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("original YAML spec must be a mapping")
	}
	if patchRoot == nil || patchRoot.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("patch must be a mapping")
	}
	clearFlowStyle(patchRoot)
	mergeYAMLPaths(origRoot, patchRoot)
	mergeYAMLComponentsSchemas(origRoot, patchRoot)

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&origNode); err != nil {
		_ = enc.Close()
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func unwrapDocumentNode(n *yaml.Node) *yaml.Node {
	if n == nil {
		return nil
	}
	if n.Kind == yaml.DocumentNode && len(n.Content) > 0 {
		return n.Content[0]
	}
	return n
}

func clearFlowStyle(n *yaml.Node) {
	if n == nil {
		return
	}
	if n.Kind == yaml.MappingNode || n.Kind == yaml.SequenceNode {
		n.Style &^= yaml.FlowStyle
	}
	for _, c := range n.Content {
		clearFlowStyle(c)
	}
}

func findMapValueNode(m *yaml.Node, key string) (*yaml.Node, int) {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil, -1
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1], i
		}
	}
	return nil, -1
}

func findMapValueNodeCI(m *yaml.Node, key string) (*yaml.Node, int) {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil, -1
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if strings.EqualFold(strings.TrimSpace(m.Content[i].Value), key) {
			return m.Content[i+1], i
		}
	}
	return nil, -1
}

func ensureMappingKey(parent *yaml.Node, key string) *yaml.Node {
	if val, _ := findMapValueNode(parent, key); val != nil && val.Kind == yaml.MappingNode {
		return val
	}
	kNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}
	vNode := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	if _, idx := findMapValueNode(parent, key); idx >= 0 {
		parent.Content[idx+1] = vNode
		return vNode
	}
	parent.Content = append(parent.Content, kNode, vNode)
	return vNode
}

func hasRefKeyNode(m *yaml.Node) bool {
	if m == nil || m.Kind != yaml.MappingNode {
		return false
	}
	v, _ := findMapValueNode(m, "$ref")
	return v != nil
}

func deleteMapKeyNode(m *yaml.Node, key string) {
	if m == nil || m.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			return
		}
	}
}

func mergeYAMLMappingNodes(base, overlay *yaml.Node) *yaml.Node {
	if base == nil || base.Kind != yaml.MappingNode || overlay == nil || overlay.Kind != yaml.MappingNode {
		return cloneYAMLNode(overlay)
	}
	// In OpenAPI 3.0, sibling properties next to $ref are ignored.
	// If one side is a $ref node and the other is an inline schema, replace the node cleanly.
	if hasRefKeyNode(base) != hasRefKeyNode(overlay) {
		replaced := cloneYAMLNode(overlay)
		replaced.HeadComment = base.HeadComment
		replaced.LineComment = base.LineComment
		replaced.FootComment = base.FootComment
		return replaced
	}
	// If schema type changes (e.g. integer -> string) and overlay doesn't specify a new format,
	// drop the stale format from base (e.g. format: int64).
	baseType, _ := findMapValueNode(base, "type")
	overlayType, _ := findMapValueNode(overlay, "type")
	overlayFmt, _ := findMapValueNode(overlay, "format")
	if baseType != nil && overlayType != nil && baseType.Value != overlayType.Value && overlayFmt == nil {
		deleteMapKeyNode(base, "format")
	}
	// If an object schema's properties are updated by the patch and the patch omits "required",
	// drop stale "required" from base so fields that became optional don't stay required forever.
	if overlayProps, _ := findMapValueNode(overlay, "properties"); overlayProps != nil {
		if overlayReq, _ := findMapValueNode(overlay, "required"); overlayReq == nil {
			deleteMapKeyNode(base, "required")
		}
	}
	for i := 0; i+1 < len(overlay.Content); i += 2 {
		okNode := overlay.Content[i]
		ovNode := overlay.Content[i+1]
		bvNode, idx := findMapValueNode(base, okNode.Value)
		if idx >= 0 {
			if bvNode.Kind == yaml.MappingNode && ovNode.Kind == yaml.MappingNode {
				base.Content[idx+1] = mergeYAMLMappingNodes(bvNode, ovNode)
			} else {
				replaced := cloneYAMLNode(ovNode)
				if replaced.LineComment == "" {
					replaced.LineComment = bvNode.LineComment
				}
				base.Content[idx+1] = replaced
			}
		} else {
			base.Content = append(base.Content, cloneYAMLNode(okNode), cloneYAMLNode(ovNode))
		}
	}
	return base
}

func cloneYAMLNode(n *yaml.Node) *yaml.Node {
	if n == nil {
		return nil
	}
	cp := *n
	if len(n.Content) > 0 {
		cp.Content = make([]*yaml.Node, len(n.Content))
		for i, c := range n.Content {
			cp.Content[i] = cloneYAMLNode(c)
		}
	}
	return &cp
}

func mergeYAMLPaths(origRoot, patchRoot *yaml.Node) {
	patchPaths, _ := findMapValueNode(patchRoot, "paths")
	if patchPaths == nil || patchPaths.Kind != yaml.MappingNode || len(patchPaths.Content) == 0 {
		return
	}
	origPaths := ensureMappingKey(origRoot, "paths")
	for i := 0; i+1 < len(patchPaths.Content); i += 2 {
		pathKey := patchPaths.Content[i].Value
		pPathNode := patchPaths.Content[i+1]
		if pPathNode == nil || pPathNode.Kind != yaml.MappingNode {
			continue
		}
		oPathNode := ensureMappingKey(origPaths, pathKey)
		for j := 0; j+1 < len(pPathNode.Content); j += 2 {
			methodKey := strings.ToLower(strings.TrimSpace(pPathNode.Content[j].Value))
			if !isHTTPMethod(methodKey) {
				continue
			}
			pOpNode := pPathNode.Content[j+1]
			oOpNode, idx := findMapValueNodeCI(oPathNode, methodKey)
			if idx >= 0 && oOpNode.Kind == yaml.MappingNode && pOpNode.Kind == yaml.MappingNode {
				oPathNode.Content[idx+1] = mergeYAMLMappingNodes(oOpNode, pOpNode)
			} else if idx >= 0 {
				oPathNode.Content[idx+1] = cloneYAMLNode(pOpNode)
			} else {
				oPathNode.Content = append(oPathNode.Content,
					&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: methodKey},
					cloneYAMLNode(pOpNode),
				)
			}
		}
	}
}

func mergeYAMLComponentsSchemas(origRoot, patchRoot *yaml.Node) {
	patchComp, _ := findMapValueNode(patchRoot, "components")
	if patchComp == nil || patchComp.Kind != yaml.MappingNode {
		return
	}
	patchSchemas, _ := findMapValueNode(patchComp, "schemas")
	if patchSchemas == nil || patchSchemas.Kind != yaml.MappingNode || len(patchSchemas.Content) == 0 {
		return
	}
	origComp := ensureMappingKey(origRoot, "components")
	origSchemas := ensureMappingKey(origComp, "schemas")
	for i := 0; i+1 < len(patchSchemas.Content); i += 2 {
		name := patchSchemas.Content[i].Value
		pSch := patchSchemas.Content[i+1]
		oSch, idx := findMapValueNode(origSchemas, name)
		if idx >= 0 && oSch.Kind == yaml.MappingNode && pSch.Kind == yaml.MappingNode {
			origSchemas.Content[idx+1] = mergeYAMLMappingNodes(oSch, pSch)
		} else if idx >= 0 {
			origSchemas.Content[idx+1] = cloneYAMLNode(pSch)
		} else {
			origSchemas.Content = append(origSchemas.Content, cloneYAMLNode(patchSchemas.Content[i]), cloneYAMLNode(pSch))
		}
	}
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
	_, baseHasRef := base["$ref"]
	_, overlayHasRef := overlay["$ref"]
	if baseHasRef != overlayHasRef {
		out := map[string]any{}
		for k, v := range overlay {
			out[k] = v
		}
		return out
	}
	out := map[string]any{}
	for k, v := range base {
		out[k] = v
	}
	if bt, ok1 := base["type"].(string); ok1 {
		if ot, ok2 := overlay["type"].(string); ok2 && bt != ot {
			if _, hasFmt := overlay["format"]; !hasFmt {
				delete(out, "format")
			}
		}
	}
	if _, hasProps := overlay["properties"]; hasProps {
		if _, hasReq := overlay["required"]; !hasReq {
			delete(out, "required")
		}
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