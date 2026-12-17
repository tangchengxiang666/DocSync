package diff

// Severity classifies drift impact.
type Severity string

const (
	SeverityBreaking Severity = "BREAKING"
	SeverityWarning  Severity = "WARNING"
	SeverityZombie   Severity = "ZOMBIE"
)

// ChangeType describes the kind of drift.
type ChangeType string

const (
	ChangeTypeAdded              ChangeType = "added"
	ChangeTypeRemoved            ChangeType = "removed"
	ChangeTypeTypeChanged        ChangeType = "type_changed"
	ChangeTypeRequiredChanged    ChangeType = "required_changed"
	ChangeTypeMissingInDoc       ChangeType = "missing_in_doc"
	ChangeTypeMissingInCode      ChangeType = "missing_in_code"
	ChangeTypePathParamName      ChangeType = "path_param_name"
	ChangeTypeDescriptionChanged ChangeType = "description_changed"
)

// CompareOptions controls diff behavior.
type CompareOptions struct {
	// Scoped skips ZOMBIE detection for doc-only endpoints (used in incremental/file scans).
	Scoped bool
	// CheckDescriptions enables detecting @Schema(description) and comment description changes.
	CheckDescriptions bool
	// SourceToSource compares two code snapshots (base vs head) instead of code vs OpenAPI doc.
	SourceToSource bool
}

// DriftItem is a single difference.
type DriftItem struct {
	Severity    Severity   `json:"severity"`
	ChangeType  ChangeType `json:"changeType"`
	Path        string     `json:"path"`
	Message     string     `json:"message"`
	OldType     string     `json:"oldType,omitempty"`
	NewType     string     `json:"newType,omitempty"`
}

// EndpointDrift groups drift for one endpoint.
type EndpointDrift struct {
	Method     string      `json:"method"`
	Path       string      `json:"path"`
	Severity   Severity    `json:"severity"`
	SourceFile string      `json:"sourceFile,omitempty"`
	Line       int         `json:"line,omitempty"`
	Items      []DriftItem `json:"items"`
}

// Report is the full diff result.
type Report struct {
	Mode              string          `json:"mode,omitempty"`
	BaseRef           string          `json:"baseRef,omitempty"`
	HeadRef           string          `json:"headRef,omitempty"`
	CheckedEndpoints  int             `json:"checkedEndpoints"`
	DriftedEndpoints  int             `json:"driftedEndpoints"`
	BreakingCount     int             `json:"breakingCount"`
	WarningCount      int             `json:"warningCount"`
	ZombieCount       int             `json:"zombieCount"`
	Endpoints         []EndpointDrift `json:"endpoints"`
}