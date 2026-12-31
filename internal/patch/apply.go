package patch

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/adapter/openapi"
	"github.com/tangchengxiang666/DocSync/internal/fileutil"
	"gopkg.in/yaml.v3"
)

var ErrSwagger2Target = errors.New("patch --apply does not support Swagger 2.0 target documents; convert the spec to OpenAPI 3.0 first or export the patch without --apply")

// ApplyToSpecFile merges patchJSON into the OpenAPI file at specPath (atomic replace).
// Preserves the original file permissions and, for YAML specs, preserves comments,
// key order, and 2-space indentation.
func ApplyToSpecFile(specPath string, patchJSON []byte) error {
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
	return fileutil.Replace(specPath, merged)
}

// MergeSpecBytes merges affected operations, schemas and referenced security schemes.
// For YAML targets, merges via yaml.Node AST so comments, key order, and 2-space indentation are preserved.
func MergeSpecBytes(orig []byte, isJSON bool, patchJSON []byte) ([]byte, error) {
	origDoc, err := parseSpecMap(orig)
	if err != nil {
		return nil, fmt.Errorf("parse original spec: %w", err)
	}
	if _, swagger := origDoc["swagger"]; swagger {
		return nil, ErrSwagger2Target
	}
	patchDoc, err := parseSpecMap(patchJSON)
	if err != nil {
		return nil, fmt.Errorf("parse patch: %w", err)
	}
	if err := validateSecuritySchemes(origDoc, patchDoc); err != nil {
		return nil, err
	}
	resolved, err := referencedPaths(origDoc, patchDoc)
	if err != nil {
		return nil, err
	}
	if isJSON {
		for path, item := range resolved {
			origDoc["paths"].(map[string]any)[path] = item
		}
		mergePaths(origDoc, patchDoc)
		for _, key := range []string{"schemas", "securitySchemes"} {
			mergeComponentSection(origDoc, patchDoc, key)
		}
		return json.MarshalIndent(origDoc, "", "  ")
	}
	return mergeSpecYAML(orig, patchJSON, resolved)
}

// Materialize only affected paths. Editing a shared Path Item in place would
// change every mount, while writing beside $ref leaves conflicting operations.
func referencedPaths(doc, patch map[string]any) (map[string]map[string]any, error) {
	paths, _ := doc["paths"].(map[string]any)
	changes, _ := patch["paths"].(map[string]any)
	resolved := map[string]map[string]any{}
	for path, change := range changes {
		item, _ := paths[path].(map[string]any)
		if _, ok := item["$ref"]; !ok {
			continue
		}
		ops, _ := change.(map[string]any)
		for method := range ops {
			if !isHTTPMethod(strings.ToLower(method)) {
				continue
			}
			local, err := openapi.ResolvePathItem(doc, item)
			if err != nil {
				return nil, fmt.Errorf("cannot patch path %q: %w", path, err)
			}
			resolved[path] = local
			break
		}
	}
	return resolved, nil
}

// Security schemes can be referenced by operations outside the patch.
// Refuse a conflicting shared name rather than changing their authentication.
func validateSecuritySchemes(orig, patch map[string]any) error {
	schemes := func(doc map[string]any) map[string]any {
		components, _ := doc["components"].(map[string]any)
		keys, _ := components["securitySchemes"].(map[string]any)
		return keys
	}
	existing := schemes(orig)
	for name, value := range schemes(patch) {
		before, exists := existing[name]
		if !exists {
			continue
		}
		a, _ := before.(map[string]any)
		b, _ := value.(map[string]any)
		for _, key := range []string{"type", "in", "name", "scheme", "flows", "openIdConnectUrl"} {
			if !reflect.DeepEqual(a[key], b[key]) {
				return fmt.Errorf("conflicting security scheme %q: %s differs", name, key)
			}
		}
	}
	return nil
}

func mergeSpecYAML(orig, patchJSON []byte, resolved map[string]map[string]any) ([]byte, error) {
	var origNode yaml.Node
	if err := yaml.Unmarshal(orig, &origNode); err != nil {
		return nil, fmt.Errorf("parse original yaml: %w", err)
	}
	// Decode directly as YAML to preserve numeric types when constructing nodes.
	var patchMap map[string]any
	if err := yaml.Unmarshal(patchJSON, &patchMap); err != nil {
		return nil, fmt.Errorf("parse patch: %w", err)
	}
	var patchNode yaml.Node
	if err := patchNode.Encode(patchMap); err != nil {
		return nil, fmt.Errorf("encode patch yaml: %w", err)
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
	for path, item := range resolved {
		target := ensureMappingKey(ensureMappingKey(origRoot, "paths"), path)
		var node yaml.Node
		if err := node.Encode(item); err != nil {
			return nil, err
		}
		clearFlowStyle(&node)
		target.Content = node.Content
	}
	mergeYAMLPaths(origRoot, patchRoot)
	for _, key := range []string{"schemas", "securitySchemes"} {
		mergeYAMLComponentSection(origRoot, patchRoot, key)
	}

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

// A loader can infer array/object from items/properties even without "type".
// Keep documentation metadata, but discard constraints for the old shape.
func obsoleteSchemaKeys(oldType, newType string, hasProps, hasItems, union bool) []string {
	if union {
		// A union replaces the old shape. A stale type would also restrict
		// alternatives of different types. Explicit overlay keys always win.
		return []string{"type", "format", "properties", "required", "additionalProperties", "items", "minItems", "maxItems", "anyOf", "oneOf", "nullable", "enum"}
	}
	if newType == "" {
		return nil
	}
	keys := []string{"anyOf", "oneOf"}
	if oldType != "" && oldType != newType {
		keys = append(keys, "format", "enum")
	}
	if newType != "object" && (oldType == "object" || hasProps) {
		keys = append(keys, "properties", "required", "additionalProperties", "minProperties", "maxProperties")
	}
	if newType != "array" && (oldType == "array" || hasItems) {
		keys = append(keys, "items", "minItems", "maxItems", "uniqueItems")
	}
	return keys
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
	choice, _ := findMapValueNode(overlay, "anyOf")
	union := choice != nil && choice.Kind == yaml.SequenceNode
	if typ, _ := findMapValueNode(overlay, "type"); union || (typ != nil && typ.Kind == yaml.ScalarNode) {
		newType := ""
		if typ != nil {
			newType = typ.Value
		}
		oldType := ""
		if prev, _ := findMapValueNode(base, "type"); prev != nil {
			oldType = prev.Value
		}
		props, _ := findMapValueNode(base, "properties")
		values, _ := findMapValueNode(base, "additionalProperties")
		items, _ := findMapValueNode(base, "items")
		for _, key := range obsoleteSchemaKeys(oldType, newType, props != nil || values != nil, items != nil, union) {
			if replacement, _ := findMapValueNode(overlay, key); replacement == nil {
				deleteMapKeyNode(base, key)
			}
		}
	}
	// A dictionary-only overlay leaves manually documented properties intact.
	// Only those explicit keys may retain their required flags.
	if req, _ := findMapValueNode(base, "required"); req != nil && req.Kind == yaml.SequenceNode {
		overlayProps, _ := findMapValueNode(overlay, "properties")
		values, _ := findMapValueNode(overlay, "additionalProperties")
		if overlayReq, _ := findMapValueNode(overlay, "required"); overlayReq == nil && (overlayProps != nil || values != nil && values.Kind == yaml.MappingNode) {
			props, _ := findMapValueNode(base, "properties")
			var keep []*yaml.Node
			if overlayProps == nil && props != nil && props.Kind == yaml.MappingNode {
				for _, key := range req.Content {
					if field, _ := findMapValueNode(props, key.Value); field != nil {
						keep = append(keep, key)
					}
				}
			}
			if len(keep) == 0 {
				deleteMapKeyNode(base, "required")
			} else {
				req.Content = keep
			}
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

func mergeYAMLComponentSection(origRoot, patchRoot *yaml.Node, section string) {
	patchComp, _ := findMapValueNode(patchRoot, "components")
	if patchComp == nil || patchComp.Kind != yaml.MappingNode {
		return
	}
	patchSchemas, _ := findMapValueNode(patchComp, section)
	if patchSchemas == nil || patchSchemas.Kind != yaml.MappingNode || len(patchSchemas.Content) == 0 {
		return
	}
	origComp := ensureMappingKey(origRoot, "components")
	origSchemas := ensureMappingKey(origComp, section)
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

func parseSpecMap(b []byte) (map[string]any, error) {
	var doc map[string]any
	if json.Valid(b) {
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.UseNumber() // Preserve int64 IDs and decimal examples in untouched operations.
		if err := dec.Decode(&doc); err != nil {
			return nil, err
		}
	} else if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, fmt.Errorf("expected a document mapping")
	}
	return doc, nil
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

func mergeComponentSection(orig, patch map[string]any, section string) {
	patchComp, _ := patch["components"].(map[string]any)
	if patchComp == nil {
		return
	}
	patchSchemas, _ := patchComp[section].(map[string]any)
	if len(patchSchemas) == 0 {
		return
	}
	origComp, _ := orig["components"].(map[string]any)
	if origComp == nil {
		origComp = map[string]any{}
		orig["components"] = origComp
	}
	origSchemas, _ := origComp[section].(map[string]any)
	if origSchemas == nil {
		origSchemas = map[string]any{}
		origComp[section] = origSchemas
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
	oldType, _ := base["type"].(string)
	newType, _ := overlay["type"].(string)
	_, union := overlay["anyOf"].([]any)
	for _, key := range obsoleteSchemaKeys(oldType, newType, base["properties"] != nil || base["additionalProperties"] != nil, base["items"] != nil, union) {
		if _, supplied := overlay[key]; !supplied {
			delete(out, key)
		}
	}
	if req, isList := base["required"].([]any); isList && overlay["required"] == nil {
		_, dictionary := overlay["additionalProperties"].(map[string]any)
		if overlay["properties"] != nil || dictionary {
			delete(out, "required")
			if props, ok := base["properties"].(map[string]any); ok && overlay["properties"] == nil {
				var keep []any
				for _, k := range req {
					if name, ok := k.(string); ok && props[name] != nil {
						keep = append(keep, name)
					}
				}
				if len(keep) > 0 {
					out["required"] = keep
				}
			}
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
