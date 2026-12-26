package ir

import (
	"maps"
	"slices"
	"strings"
)

// Contract is the unified intermediate representation of API surface.
type Contract struct {
	Endpoints []Endpoint
	Swagger2  bool // Readable by check, incompatible with OpenAPI 3 patch writes.
}

// Endpoint describes one HTTP operation.
type Endpoint struct {
	Method              string
	Path                string
	Summary             string
	Controller          string // declaring class or receiver when exposed by the parser
	MethodName          string // named route handler, empty for anonymous functions
	RequestBodyRequired *bool  // nil when the framework does not establish this
	Parameters          []Parameter
	APIKeyHeaders       []APIKeyHeader
	// FormQueryNames records Spring fields that also accept query input.
	FormQueryNames     []string
	RequestBody        *Schema
	RequestContentType string // defaults to application/json when empty
	Responses          map[string]*Schema
	SourceFile         string
	Line               int
}

// APIKeyHeader is an OpenAPI apiKey security scheme, not an ordinary header parameter.
type APIKeyHeader struct {
	Scheme, Name string
	Optional     bool
}

// Parameter is a path, query, header, or cookie parameter.
type Parameter struct {
	Name        string
	In          string // path, query, header, cookie
	Style       string // OpenAPI serialization style when non-default
	Required    bool
	Schema      *Schema
	Description string
}

// AppendQueryFields keeps flattened DTO parameters stable across exports.
func (ep *Endpoint) AppendQueryFields(properties map[string]*Schema) {
	for _, name := range slices.Sorted(maps.Keys(properties)) {
		prop := properties[name]
		if prop != nil {
			ep.Parameters = append(ep.Parameters, Parameter{Name: name, In: "query", Required: prop.Required, Schema: prop, Description: prop.Description})
		}
	}
}

// Key identifies a parameter by location and name. HTTP header names are
// case-insensitive, while query and path parameter names are case-sensitive.
func (p Parameter) Key() string {
	name := p.Name
	if p.In == "header" {
		name = strings.ToLower(name)
	}
	return p.In + "." + name
}

// Schema describes a JSON-like type tree.
type Schema struct {
	Name                 string // optional source type name for reusable components.schemas ($ref)
	Type                 string // string, integer, number, boolean, array, object, any
	Format               string
	Required             bool
	Description          string
	Example              string
	Enum                 []string
	MinLength            *int
	MaxLength            *int
	Minimum              *float64
	Maximum              *float64
	Pattern              string
	Items                *Schema
	AdditionalProperties *Schema
	Properties           map[string]*Schema
	Nullable             bool
	// JSON examples describe values, but cannot declare which properties are required.
	RequiredFieldsUnknown bool
}
