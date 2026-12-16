package ir

// Contract is the unified intermediate representation of API surface.
type Contract struct {
	Endpoints []Endpoint
}

// Endpoint describes one HTTP operation.
type Endpoint struct {
	Method             string
	Path               string
	Summary            string
	Parameters         []Parameter
	RequestBody        *Schema
	RequestContentType string // defaults to application/json when empty
	Responses          map[string]*Schema
	SourceFile         string
	Line               int
}

// Parameter is a path, query, or header parameter.
type Parameter struct {
	Name        string
	In          string // path, query, header
	Required    bool
	Schema      *Schema
	Description string
}

// Schema describes a JSON-like type tree.
type Schema struct {
	Name        string // optional source type name for reusable components.schemas ($ref)
	Type        string // string, integer, number, boolean, array, object, any
	Format      string
	Required    bool
	Description string
	Example     string
	Enum        []string
	MinLength   *int
	MaxLength   *int
	Minimum     *float64
	Maximum     *float64
	Pattern     string
	Items       *Schema
	Properties  map[string]*Schema
	Nullable    bool
}