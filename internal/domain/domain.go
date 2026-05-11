package domain

type Severity string

const (
	SeverityCritical Severity = "critical"
	SeverityHigh     Severity = "high"
	SeverityMedium   Severity = "medium"
	SeverityLow      Severity = "low"
	SeverityInfo     Severity = "info"
)

type Confidence string

const (
	ConfidenceHigh   Confidence = "high"
	ConfidenceMedium Confidence = "medium"
	ConfidenceLow    Confidence = "low"
)

type SourceLocation struct {
	File    string `json:"file"`
	Line    int    `json:"line,omitempty"`
	Address string `json:"address,omitempty"`
}

type Candidate struct {
	ID                 string           `json:"id"`
	Kind               string           `json:"kind"`
	Name               string           `json:"name"`
	Source             string           `json:"source"`
	FromVersion        string           `json:"fromVersion,omitempty"`
	ToVersion          string           `json:"toVersion,omitempty"`
	FromConstraint     string           `json:"fromConstraint,omitempty"`
	ToConstraint       string           `json:"toConstraint,omitempty"`
	SemverJump         string           `json:"semverJump"`
	ModuleCall         string           `json:"moduleCall,omitempty"`
	Workspace          string           `json:"workspace,omitempty"`
	LocalPath          string           `json:"localPath,omitempty"`
	ConsumerRoot       string           `json:"consumerRoot,omitempty"`
	DetectedFrom       []SourceLocation `json:"detectedFrom"`
	AffectedWorkspaces []string         `json:"affectedWorkspaces"`
}

type AllowedUpdateNoise struct {
	TagKeys []string `json:"tag_keys,omitempty" yaml:"tag_keys"`
}

type Workspace struct {
	ID                 string             `json:"id" yaml:"id"`
	Path               string             `json:"path" yaml:"path"`
	Criticality        string             `json:"criticality" yaml:"criticality"`
	Owners             []string           `json:"owners" yaml:"owners"`
	Inferred           bool               `json:"inferred" yaml:"-"`
	AbsolutePath       string             `json:"-" yaml:"-"`
	BackendConfig      []string           `json:"-" yaml:"backend_config"`
	VarFiles           []string           `json:"-" yaml:"var_files"`
	Env                map[string]string  `json:"-" yaml:"env"`
	AllowedUpdateNoise AllowedUpdateNoise `json:"-" yaml:"allowed_update_noise"`
}

type Impact struct {
	ID                 string           `json:"id,omitempty"`
	WorkspaceID        string           `json:"workspace_id,omitempty"`
	CandidateIDs       []string         `json:"candidate_ids,omitempty"`
	Kind               string           `json:"kind"`
	Severity           Severity         `json:"severity"`
	Confidence         Confidence       `json:"confidence"`
	ResourceAddress    string           `json:"resource_address,omitempty"`
	ResourceType       string           `json:"resource_type,omitempty"`
	DataSourceType     string           `json:"data_source_type,omitempty"`
	Provider           string           `json:"provider,omitempty"`
	ChangeType         string           `json:"change_type,omitempty"`
	AttributePath      []string         `json:"attribute_path,omitempty"`
	ActionsBefore      []string         `json:"actions_before,omitempty"`
	ActionsAfter       []string         `json:"actions_after,omitempty"`
	ReplacePaths       [][]string       `json:"replace_paths,omitempty"`
	ChangedAttributes  []string         `json:"changed_attributes,omitempty"`
	ModuleSource       string           `json:"module_source,omitempty"`
	ObjectKind         string           `json:"object_kind,omitempty"`
	Name               string           `json:"name,omitempty"`
	FromVersion        string           `json:"from_version,omitempty"`
	ToVersion          string           `json:"to_version,omitempty"`
	UsedBy             []SourceLocation `json:"used_by,omitempty"`
	ConsumerReferences []SourceLocation `json:"consumer_references,omitempty"`
	RiskScore          int              `json:"risk_score,omitempty"`
	Message            string           `json:"message"`
	RecommendedActions []string         `json:"recommended_actions,omitempty"`
	AffectedResources  int              `json:"affected_resources,omitempty"`
	UnknownPathCount   int              `json:"unknown_path_count,omitempty"`
}

func ActionSeverity(actionKind, criticality string) Severity {
	if actionKind == "replace" || actionKind == "delete" {
		if criticality == "critical" {
			return SeverityCritical
		}
		return SeverityHigh
	}
	if actionKind == "update" {
		return SeverityMedium
	}
	if actionKind == "create" || actionKind == "read" {
		return SeverityLow
	}
	return SeverityInfo
}

func RiskScore(severity Severity, confidence Confidence, criticality string, affectedResources int) int {
	return int(severityWeight(severity) * confidenceWeight(confidence) * criticalityWeight(criticality) * blastRadiusWeight(affectedResources))
}

func severityWeight(severity Severity) float64 {
	switch severity {
	case SeverityCritical:
		return 100
	case SeverityHigh:
		return 60
	case SeverityMedium:
		return 30
	case SeverityLow:
		return 10
	default:
		return 1
	}
}

func confidenceWeight(confidence Confidence) float64 {
	switch confidence {
	case ConfidenceHigh:
		return 1
	case ConfidenceLow:
		return 0.4
	default:
		return 0.75
	}
}

func criticalityWeight(criticality string) float64 {
	switch criticality {
	case "critical":
		return 2
	case "high":
		return 1.5
	case "low":
		return 0.5
	default:
		return 1
	}
}

func blastRadiusWeight(affectedResources int) float64 {
	if affectedResources <= 1 {
		return 1.301
	}
	if affectedResources < 10 {
		return 1.7
	}
	return 3
}
