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
	SyntheticPathNames  map[string]bool // Unnamed non-capturing regex segments, never real argument names.
	RouteApproximate    bool            // static route contains a fallback or representative expansion
	Method              string
	Path                string
	Summary             string
	Controller          string // declaring class or receiver when exposed by the parser
	MethodName          string // named route handler, empty for anonymous functions
	RequestBodyRequired *bool  // nil when the framework does not establish this
	Parameters          []Parameter
	Security            []SecurityRequirement
	// FormQueryNames records Spring fields that also accept query input.
	FormQueryNames       []string
	RequestBody          *Schema
	RequestContentType   string // defaults to application/json when empty
	Responses            map[string]*Schema
	ResponseContentTypes map[string]string `json:",omitempty"` // non-JSON media types by status code
	SourceFile           string
	Line                 int
}

// SetResponseContentType records the selected representation for a response
// without allocating a second map for ordinary JSON or bodyless responses.
func (ep *Endpoint) SetResponseContentType(code, media string) {
	if media == "" || media == "application/json" || ep.Responses[code] == nil {
		delete(ep.ResponseContentTypes, code)
		return
	}
	if ep.ResponseContentTypes == nil {
		ep.ResponseContentTypes = make(map[string]string)
	}
	ep.ResponseContentTypes[code] = media
}

// SecurityRequirement keeps the scheme definition separate from the scopes
// requested by this operation. Never copy application credentials here.
type SecurityRequirement struct {
	ID         string
	Definition SecurityScheme
	Scopes     []string
	Optional   bool
}

type SecurityScheme struct {
	Type         string               `json:"type" yaml:"type"`
	In           string               `json:"in,omitempty" yaml:"in,omitempty"`
	Name         string               `json:"name,omitempty" yaml:"name,omitempty"`
	Scheme       string               `json:"scheme,omitempty" yaml:"scheme,omitempty"`
	BearerFormat string               `json:"bearerFormat,omitempty" yaml:"bearerFormat,omitempty"`
	Flows        map[string]OAuthFlow `json:"flows,omitempty" yaml:"flows,omitempty"`
}

type OAuthFlow struct {
	AuthorizationURL string            `json:"authorizationUrl,omitempty" yaml:"authorizationUrl,omitempty"`
	TokenURL         string            `json:"tokenUrl,omitempty" yaml:"tokenUrl,omitempty"`
	RefreshURL       string            `json:"refreshUrl,omitempty" yaml:"refreshUrl,omitempty"`
	Scopes           map[string]string `json:"scopes" yaml:"scopes"`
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

// IsReservedHeader identifies reads that OpenAPI ignores as header parameters.
// Media types and authentication belong in content and security definitions.
func IsReservedHeader(name string) bool {
	switch strings.ToLower(name) {
	case "accept", "content-type", "authorization":
		return true
	}
	return false
}

// Schema describes a JSON-like type tree.
type Schema struct {
	Name                 string // optional source type name for reusable components.schemas ($ref)
	Type                 string // string, integer, number, boolean, array, object, any
	Format               string
	Required             bool
	ReadOnly             bool `json:",omitempty"`
	Description          string
	Example              string
	Default              any `json:",omitempty"` // Known JSON literal. Zero, false and "" are valid defaults.
	Enum                 []string
	IntegerEnum          []int64
	MinItems             *int
	MaxItems             *int
	MinLength            *int
	MaxLength            *int
	Minimum              *float64
	Maximum              *float64
	Pattern              string
	Items                *Schema
	AdditionalProperties *Schema
	AnyOf                []*Schema // alternatives, with common shape projected for comparisons
	Properties           map[string]*Schema
	Nullable             bool
	// JSON examples describe values, but cannot declare which properties are required.
	RequiredFieldsUnknown bool
}
