package diff

import (
	"fmt"
	"sort"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

type endpointKey struct {
	method string
	tmpl   string
}

// CompareScoped is like Compare but skips ZOMBIE detection for doc-only endpoints
// (incremental scans may omit controllers that still exist in the full codebase).
func CompareScoped(code, doc *ir.Contract) *Report {
	return CompareWithOptions(code, doc, CompareOptions{Scoped: true})
}

func Compare(code, doc *ir.Contract) *Report {
	return CompareWithOptions(code, doc, CompareOptions{})
}

// CompareWithOptions compares code and doc contracts with configurable diff options.
func CompareWithOptions(code, doc *ir.Contract, opts CompareOptions) *Report {
	return compareInternal(code, doc, opts)
}

func compareInternal(code, doc *ir.Contract, opts CompareOptions) *Report {
	if code == nil {
		code = &ir.Contract{}
	}
	if doc == nil {
		doc = &ir.Contract{}
	}
	codeMap := map[endpointKey][]ir.Endpoint{}
	docMap := map[endpointKey][]ir.Endpoint{}
	docHasPath := map[string]bool{}
	for _, ep := range code.Endpoints {
		k := endpointKey{method: ep.Method, tmpl: TemplatePath(ep.Path)}
		codeMap[k] = append(codeMap[k], ep)
	}
	for _, ep := range doc.Endpoints {
		tmpl := TemplatePath(ep.Path)
		k := endpointKey{method: ep.Method, tmpl: tmpl}
		docMap[k] = append(docMap[k], ep)
		docHasPath[tmpl] = true
	}

	keys := map[endpointKey]bool{}
	for k := range codeMap {
		keys[k] = true
	}
	for k := range docMap {
		keys[k] = true
	}

	var drifts []EndpointDrift
	checked := 0

	keyList := make([]endpointKey, 0, len(keys))
	for k := range keys {
		keyList = append(keyList, k)
	}
	sort.Slice(keyList, func(i, j int) bool {
		if keyList[i].tmpl != keyList[j].tmpl {
			return keyList[i].tmpl < keyList[j].tmpl
		}
		return keyList[i].method < keyList[j].method
	})

	for _, k := range keyList {
		ce := codeMap[k]
		de := docMap[k]
		if len(ce) == 0 && len(de) > 0 {
			if allCE := codeMap[endpointKey{method: "ALL", tmpl: k.tmpl}]; len(allCE) > 0 {
				epC := allCE[0]
				epD := de[0]
				checked++
				items := compareEndpoints(epC, epD, opts)
				if len(items) > 0 {
					sev := maxSeverity(items)
					drifts = append(drifts, EndpointDrift{
						Method: epD.Method, Path: epD.Path,
						Severity: sev, SourceFile: epC.SourceFile, Line: epC.Line, Items: items,
					})
				}
				continue
			}
			if opts.Scoped {
				continue
			}
			for _, ep := range de {
				checked++
				if opts.SourceToSource {
					drifts = append(drifts, EndpointDrift{
						Method: ep.Method, Path: ep.Path,
						Severity: SeverityBreaking,
						Items: []DriftItem{{
							Severity: SeverityBreaking, ChangeType: ChangeTypeRemoved,
							Path: "endpoint", Message: "endpoint removed in head revision",
						}},
					})
					continue
				}
				drifts = append(drifts, EndpointDrift{
					Method: ep.Method, Path: ep.Path,
					Severity: SeverityZombie,
					Items: []DriftItem{{
						Severity: SeverityZombie, ChangeType: ChangeTypeMissingInCode,
						Path: "endpoint", Message: "endpoint exists in doc, not found in code",
					}},
				})
			}
			continue
		}
		if len(de) == 0 && len(ce) > 0 {
			if k.method == "ALL" && docHasPath[k.tmpl] {
				continue
			}
			for _, ep := range ce {
				checked++
				ct := ChangeTypeMissingInDoc
				msg := "endpoint exists in code, missing in OpenAPI spec"
				if opts.SourceToSource {
					ct = ChangeTypeAdded
					msg = "endpoint added in head revision"
				}
				drifts = append(drifts, EndpointDrift{
					Method: ep.Method, Path: ep.Path,
					Severity: SeverityWarning, SourceFile: ep.SourceFile, Line: ep.Line,
					Items: []DriftItem{{
						Severity: SeverityWarning, ChangeType: ct,
						Path: "endpoint", Message: msg,
					}},
				})
			}
			continue
		}
		if len(ce) > 0 && len(de) > 0 {
			epC := ce[0]
			epD := de[0]
			checked++
			items := compareEndpoints(epC, epD, opts)
			if len(items) > 0 {
				sev := maxSeverity(items)
				drifts = append(drifts, EndpointDrift{
					Method: epC.Method, Path: epC.Path,
					Severity: sev, SourceFile: epC.SourceFile, Line: epC.Line, Items: items,
				})
			}
		}
	}

	sortDrifts(drifts)

	report := &Report{
		CheckedEndpoints: checked,
		DriftedEndpoints: len(drifts),
		Endpoints:        drifts,
	}
	for _, ed := range drifts {
		switch ed.Severity {
		case SeverityBreaking:
			report.BreakingCount++
		case SeverityWarning:
			report.WarningCount++
		case SeverityZombie:
			report.ZombieCount++
		}
	}
	return report
}

func compareEndpoints(code, doc ir.Endpoint, opts CompareOptions) []DriftItem {
	code = code.WithDocumentNames(&doc).WithFormBindings(&doc)
	var items []DriftItem
	if opts.CheckDescriptions {
		items = append(items, compareDescription("summary", code.Summary, doc.Summary, opts)...)
	}
	items = append(items, comparePathParamNames(code.Path, doc.Path)...)
	items = append(items, compareParams(code.Parameters, doc.Parameters, opts)...)
	items = append(items, compareSchema("requestBody", code.RequestBody, doc.RequestBody, true, opts)...)
	items = append(items, compareResponse(code.Responses, doc.Responses, opts)...)
	return items
}

func comparePathParamNames(cp, dp string) []DriftItem {
	cc := ir.PathParamNames(cp)
	dc := ir.PathParamNames(dp)
	if len(cc) != len(dc) {
		return nil
	}
	var items []DriftItem
	for i := range cc {
		if cc[i] != dc[i] {
			items = append(items, DriftItem{
				Severity: SeverityWarning, ChangeType: ChangeTypePathParamName,
				Path: "path", Message: fmt.Sprintf("path parameter name mismatch (%s vs %s)", cc[i], dc[i]),
			})
		}
	}
	return items
}

func compareParams(codeParams, docParams []ir.Parameter, opts CompareOptions) []DriftItem {
	codeMap := map[string]ir.Parameter{}
	docMap := map[string]ir.Parameter{}
	for _, p := range codeParams {
		codeMap[p.Key()] = p
	}
	for _, p := range docParams {
		docMap[p.Key()] = p
	}
	var items []DriftItem
	for key, cp := range codeMap {
		k := cp.In + "." + cp.Name
		dp, ok := docMap[key]
		if !ok {
			sev, ct, msg := paramAddedItem(k, cp.Required, opts)
			items = append(items, DriftItem{Severity: sev, ChangeType: ct, Path: k, Message: msg})
			continue
		}
		items = append(items, compareRequiredChange(k, cp.Required, dp.Required, true)...)
		if !schemaTypesLooselyEqual(cp.Schema, dp.Schema) {
			reportTypeChanged(k, cp.Schema, dp.Schema, true, &items)
		} else if cp.Schema != nil && dp.Schema != nil && cp.Schema.Type == dp.Schema.Type && (cp.Schema.Type == "object" || cp.Schema.Type == "array") {
			walkSchema(k, cp.Schema, dp.Schema, true, opts, &items, map[string]bool{})
		}
		if opts.CheckDescriptions {
			items = append(items, compareDescription(k, cp.Description, dp.Description, opts)...)
		}
	}
	for key, dp := range docMap {
		if _, ok := codeMap[key]; !ok {
			k := dp.In + "." + dp.Name
			// Doc-only headers are commonly injected globally by gateways, filters, or middleware
			// rather than declared per-controller method; do not report them as removed from code.
			if !opts.SourceToSource && dp.In == "header" {
				continue
			}
			msg := fmt.Sprintf("- %s (removed from code)", k)
			if opts.SourceToSource {
				msg = fmt.Sprintf("- %s (removed in head)", k)
			}
			items = append(items, DriftItem{
				Severity: SeverityWarning, ChangeType: ChangeTypeRemoved,
				Path: k, Message: msg,
			})
		}
	}
	return items
}

func compareRequiredChange(path string, codeReq, docReq bool, request bool) []DriftItem {
	if codeReq == docReq {
		return nil
	}
	var items []DriftItem
	if request {
		if codeReq && !docReq {
			items = append(items, DriftItem{
				Severity: SeverityBreaking, ChangeType: ChangeTypeRequiredChanged,
				Path: path, Message: "parameter became required",
			})
		} else if !codeReq && docReq {
			items = append(items, DriftItem{
				Severity: SeverityWarning, ChangeType: ChangeTypeRequiredChanged,
				Path: path, Message: "parameter became optional",
			})
		}
	} else {
		if !codeReq && docReq {
			items = append(items, DriftItem{
				Severity: SeverityBreaking, ChangeType: ChangeTypeRequiredChanged,
				Path: path, Message: "response parameter became optional in code",
			})
		} else if codeReq && !docReq {
			items = append(items, DriftItem{
				Severity: SeverityWarning, ChangeType: ChangeTypeRequiredChanged,
				Path: path, Message: "response parameter became required in code",
			})
		}
	}
	return items
}

func compareResponse(code, doc map[string]*ir.Schema, opts CompareOptions) []DriftItem {
	codeStatus, cs := pickResponse(code)
	docStatus, ds := pickResponse(doc)
	status := codeStatus
	if status == "" {
		status = docStatus
	}
	return compareSchema("response."+status, cs, ds, false, opts)
}

// Use a stable success code and label drift with the actual response selected.
func pickResponse(m map[string]*ir.Schema) (string, *ir.Schema) {
	var status string
	for key, schema := range m {
		if schema != nil && strings.HasPrefix(key, "2") && (status == "" || key < status) {
			status = key
		}
	}
	return status, m[status]
}

// BodyMatches lets sync adapters keep handwritten examples when only another
// part of the endpoint drifted. Use the same structural rules as check.
func BodyMatches(code, doc *ir.Schema, request bool) bool {
	return len(compareSchema("body", code, doc, request, CompareOptions{})) == 0
}

func compareSchema(prefix string, code, doc *ir.Schema, request bool, opts CompareOptions) []DriftItem {
	if code == nil && doc == nil {
		return nil
	}
	if code == nil && doc != nil {
		sev := SeverityBreaking
		msg := "response body removed from code"
		if request {
			sev = SeverityBreaking
			msg = "required request body removed from code"
		}
		return []DriftItem{{
			Severity: sev, ChangeType: ChangeTypeRemoved, Path: prefix, Message: msg,
		}}
	}
	if code != nil && doc == nil {
		if code.Type == "any" {
			return nil
		}
		sev, ct, msg := schemaAddedItem(prefix, request, code.Required, opts)
		return []DriftItem{{Severity: sev, ChangeType: ct, Path: prefix, Message: msg}}
	}
	var items []DriftItem
	walkSchema(prefix, code, doc, request, opts, &items, map[string]bool{})
	return items
}

func walkSchema(path string, code, doc *ir.Schema, request bool, opts CompareOptions, items *[]DriftItem, visited map[string]bool) {
	if code == nil || doc == nil {
		return
	}
	if visited[path] {
		return
	}
	visited[path] = true

	if code.Type == "any" || doc.Type == "any" {
		if !schemaTypesLooselyEqual(code, doc) {
			reportTypeChanged(path, code, doc, request, items)
		}
		return
	}
	if (code.Type == "null" && doc.Type == "object" && len(doc.Properties) == 0) ||
		(doc.Type == "null" && code.Type == "object" && len(code.Properties) == 0) {
		return
	}

	if code.Type == "array" || doc.Type == "array" {
		if code.Type != doc.Type {
			reportTypeChanged(path, code, doc, request, items)
			return
		}
		ci, di := code.Items, doc.Items
		if ci == nil {
			ci = &ir.Schema{Type: "any"}
		}
		if di == nil {
			di = &ir.Schema{Type: "any"}
		}
		walkSchema(path+"[]", ci, di, request, opts, items, visited)
		return
	}

	if code.Type != doc.Type {
		reportTypeChanged(path, code, doc, request, items)
		return
	}
	if code.Type != "object" && !schemaTypesLooselyEqual(code, doc) {
		reportTypeChanged(path, code, doc, request, items)
		return
	}

	if code.Type == "object" || doc.Type == "object" || len(code.Properties) > 0 || len(doc.Properties) > 0 {
		if code.AdditionalProperties != nil && doc.AdditionalProperties != nil {
			walkSchema(path+".*", code.AdditionalProperties, doc.AdditionalProperties, request, opts, items, visited)
		}
		codeProps := code.Properties
		docProps := doc.Properties
		if codeProps == nil {
			codeProps = map[string]*ir.Schema{}
		}
		if docProps == nil {
			docProps = map[string]*ir.Schema{}
		}
		for name, cs := range codeProps {
			fp := path + "." + name
			ds, ok := docProps[name]
			if !ok {
				sev, ct, msg := fieldAddedItem(fp, request, cs.Required, opts)
				*items = append(*items, DriftItem{Severity: sev, ChangeType: ct, Path: fp, Message: msg})
				continue
			}
			if !doc.RequiredFieldsUnknown {
				*items = append(*items, compareFieldRequired(fp, cs.Required, ds.Required, request)...)
			}
			if opts.CheckDescriptions {
				*items = append(*items, compareDescription(fp, cs.Description, ds.Description, opts)...)
			}
			if cs.Type == "array" && ds.Type == "array" {
				walkSchema(fp+"[]", safeItems(cs), safeItems(ds), request, opts, items, visited)
				continue
			}
			if cs.Type == "object" || ds.Type == "object" || len(cs.Properties) > 0 || len(ds.Properties) > 0 {
				walkSchema(fp, cs, ds, request, opts, items, visited)
				continue
			}
			if !schemaTypesLooselyEqual(cs, ds) {
				reportTypeChanged(fp, cs, ds, request, items)
			}
		}
		for name := range docProps {
			if _, ok := codeProps[name]; !ok {
				fp := path + "." + name
				sev := SeverityWarning
				if !request {
					sev = SeverityBreaking
				}
				msg := fmt.Sprintf("- %s (removed from code)", fp)
				if opts.SourceToSource {
					msg = fmt.Sprintf("- %s (removed in head)", fp)
				}
				*items = append(*items, DriftItem{
					Severity: sev, ChangeType: ChangeTypeRemoved,
					Path: fp, Message: msg,
				})
			}
		}
	}
}

func compareDescription(path, codeDesc, docDesc string, opts CompareOptions) []DriftItem {
	cd := normalizeDesc(codeDesc)
	dd := normalizeDesc(docDesc)
	if cd == dd {
		return nil
	}
	if !opts.SourceToSource && cd == "" {
		return nil
	}
	if opts.SourceToSource && cd == "" && dd != "" {
		return []DriftItem{{
			Severity: SeverityWarning, ChangeType: ChangeTypeDescriptionChanged, Path: path,
			Message: fmt.Sprintf("description removed in head (was %q)", truncateDesc(dd)),
		}}
	}
	var msg string
	if dd == "" {
		msg = fmt.Sprintf("description added in code (%q)", truncateDesc(cd))
		if opts.SourceToSource {
			msg = fmt.Sprintf("description added in head (%q)", truncateDesc(cd))
		}
	} else {
		msg = fmt.Sprintf("description changed (%q -> %q)", truncateDesc(dd), truncateDesc(cd))
	}
	return []DriftItem{{
		Severity: SeverityWarning, ChangeType: ChangeTypeDescriptionChanged,
		Path: path, Message: msg,
	}}
}

func paramAddedItem(path string, required bool, opts CompareOptions) (Severity, ChangeType, string) {
	if opts.SourceToSource {
		sev := SeverityWarning
		msg := fmt.Sprintf("+ %s (added in head)", path)
		if required {
			sev = SeverityBreaking
			msg = fmt.Sprintf("+ %s required parameter (added in head)", path)
		}
		return sev, ChangeTypeAdded, msg
	}
	sev := SeverityWarning
	msg := fmt.Sprintf("+ %s (missing in doc)", path)
	if required {
		sev = SeverityBreaking
		msg = fmt.Sprintf("+ %s required parameter (missing in doc)", path)
	}
	return sev, ChangeTypeAdded, msg
}

func schemaAddedItem(path string, request, required bool, opts CompareOptions) (Severity, ChangeType, string) {
	if opts.SourceToSource {
		sev := SeverityWarning
		msg := fmt.Sprintf("+ %s (added in head)", path)
		if request && required {
			sev = SeverityBreaking
			msg = fmt.Sprintf("+ %s required request body (added in head)", path)
		}
		return sev, ChangeTypeAdded, msg
	}
	sev := SeverityWarning
	msg := "missing in doc"
	if request && required {
		sev = SeverityBreaking
		msg = "required request body missing in doc"
	}
	return sev, ChangeTypeMissingInDoc, msg
}

func fieldAddedItem(path string, request, required bool, opts CompareOptions) (Severity, ChangeType, string) {
	if opts.SourceToSource {
		sev := SeverityWarning
		msg := fmt.Sprintf("+ %s (added in head)", path)
		if request && required {
			sev = SeverityBreaking
			msg = fmt.Sprintf("+ %s required field (added in head)", path)
		}
		return sev, ChangeTypeAdded, msg
	}
	sev := SeverityWarning
	msg := fmt.Sprintf("+ %s (missing in doc)", path)
	if request && required {
		sev = SeverityBreaking
		msg = fmt.Sprintf("+ %s required field (missing in doc)", path)
	}
	return sev, ChangeTypeMissingInDoc, msg
}

func normalizeDesc(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.TrimSpace(s)
}

func truncateDesc(s string) string {
	r := []rune(s)
	if len(r) <= 48 {
		return s
	}
	return string(r[:45]) + "..."
}

func safeItems(s *ir.Schema) *ir.Schema {
	if s == nil || s.Items == nil {
		return &ir.Schema{Type: "any"}
	}
	return s.Items
}

func compareFieldRequired(path string, codeReq, docReq bool, request bool) []DriftItem {
	if codeReq == docReq {
		return nil
	}
	var sev Severity
	var msg string
	if request {
		if codeReq && !docReq {
			sev = SeverityBreaking
			msg = "field became required"
		} else {
			sev = SeverityWarning
			msg = "field became optional"
		}
	} else {
		if !codeReq && docReq {
			sev = SeverityBreaking
			msg = "response field became optional in code"
		} else {
			sev = SeverityWarning
			msg = "response field became required in code"
		}
	}
	return []DriftItem{{Severity: sev, ChangeType: ChangeTypeRequiredChanged, Path: path, Message: msg}}
}

func reportTypeChanged(path string, code, doc *ir.Schema, request bool, items *[]DriftItem) {
	_ = request
	*items = append(*items, DriftItem{
		Severity: SeverityBreaking, ChangeType: ChangeTypeTypeChanged,
		Path: path, Message: fmt.Sprintf("type changed (%s -> %s)", typeLabel(doc), typeLabel(code)),
		OldType: typeLabel(doc), NewType: typeLabel(code),
	})
}

func schemaTypesLooselyEqual(a, b *ir.Schema) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if a.Type == "any" || b.Type == "any" {
		// A heterogeneous union is not a wildcard. Only compare known
		// alternatives; an untyped schema still accepts any value.
		left, right := typeLabel(a), typeLabel(b)
		return left == "any" || right == "any" || left == right
	}
	if a.Type != b.Type {
		return false
	}
	if a.Format != "" && b.Format != "" && a.Format != b.Format {
		return false
	}
	return true
}

func typeLabel(s *ir.Schema) string {
	if s == nil {
		return "any"
	}
	if s.Type == "any" && len(s.AnyOf) > 0 {
		var types []string
		seen := map[string]bool{}
		for _, part := range s.AnyOf {
			if part.Type == "any" {
				return "any"
			}
			if !seen[part.Type] {
				types = append(types, part.Type)
				seen[part.Type] = true
			}
		}
		sort.Strings(types)
		return strings.Join(types, " | ")
	}
	if s.Format != "" {
		return s.Type + "(" + s.Format + ")"
	}
	return s.Type
}

func maxSeverity(items []DriftItem) Severity {
	sev := SeverityWarning
	for _, it := range items {
		sev = higherSeverity(sev, it.Severity)
	}
	return sev
}

func higherSeverity(a, b Severity) Severity {
	rank := map[Severity]int{SeverityZombie: 1, SeverityWarning: 2, SeverityBreaking: 3}
	if rank[b] > rank[a] {
		return b
	}
	return a
}

func sortDrifts(drifts []EndpointDrift) {
	rank := map[Severity]int{SeverityBreaking: 0, SeverityWarning: 1, SeverityZombie: 2}
	sort.Slice(drifts, func(i, j int) bool {
		ri, rj := rank[drifts[i].Severity], rank[drifts[j].Severity]
		if ri != rj {
			return ri < rj
		}
		if drifts[i].Path != drifts[j].Path {
			return drifts[i].Path < drifts[j].Path
		}
		return drifts[i].Method < drifts[j].Method
	})
	for i := range drifts {
		sort.Slice(drifts[i].Items, func(a, b int) bool {
			ia, ib := drifts[i].Items[a], drifts[i].Items[b]
			if ia.Path != ib.Path {
				return ia.Path < ib.Path
			}
			if ia.ChangeType != ib.ChangeType {
				return ia.ChangeType < ib.ChangeType
			}
			return ia.Message < ib.Message
		})
	}
}
