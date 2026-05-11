package modulediff

import (
	"encoding/json"
	"path/filepath"

	"github.com/ydah/terraforetell/internal/domain"
	"github.com/ydah/terraforetell/internal/hclrefs"
)

type API struct {
	Module            string                                 `json:"module"`
	Version           string                                 `json:"version,omitempty"`
	Variables         map[string]hclrefs.Variable            `json:"variables"`
	Outputs           map[string]hclrefs.Output              `json:"outputs"`
	RequiredProviders map[string]hclrefs.ProviderRequirement `json:"required_providers"`
	RequiredVersion   string                                 `json:"required_version,omitempty"`
}

type DiffOptions struct {
	OldRoot              string
	NewRoot              string
	ConsumerRoot         string
	Source               string
	FromVersion          string
	ToVersion            string
	ModuleCall           string
	WorkspaceID          string
	WorkspaceCriticality string
	CandidateIDs         []string
}

func ParseAPI(root string, source string, version string) (API, error) {
	model, err := hclrefs.ParseRoot(root)
	if err != nil {
		return API{}, err
	}
	if source == "" {
		source = filepath.Base(root)
	}
	return API{
		Module:            source,
		Version:           version,
		Variables:         model.Variables,
		Outputs:           model.Outputs,
		RequiredProviders: model.RequiredProviders,
		RequiredVersion:   model.RequiredVersion,
	}, nil
}

func Diff(options DiffOptions) ([]domain.Impact, error) {
	oldAPI, err := ParseAPI(options.OldRoot, options.Source, options.FromVersion)
	if err != nil {
		return nil, err
	}
	newAPI, err := ParseAPI(options.NewRoot, options.Source, options.ToVersion)
	if err != nil {
		return nil, err
	}
	consumerRefs := map[string][]domain.SourceLocation{}
	if options.ConsumerRoot != "" {
		model, err := hclrefs.ParseRoot(options.ConsumerRoot)
		if err == nil {
			consumerRefs = moduleOutputReferences(model)
		}
	}
	var impacts []domain.Impact
	impacts = append(impacts, compareVariables(oldAPI, newAPI, options)...)
	impacts = append(impacts, compareOutputs(oldAPI, newAPI, options, consumerRefs)...)
	impacts = append(impacts, compareProviderRequirements(oldAPI, newAPI, options)...)
	return impacts, nil
}

func compareVariables(oldAPI, newAPI API, options DiffOptions) []domain.Impact {
	var impacts []domain.Impact
	for name, oldVariable := range oldAPI.Variables {
		newVariable, ok := newAPI.Variables[name]
		if !ok {
			impacts = append(impacts, moduleImpact(oldAPI, options, "variable", name, "removed", domain.SeverityMedium, "Input variable "+name+" was removed from module API.", nil))
			continue
		}
		if oldVariable.HasDefault && !newVariable.HasDefault {
			impacts = append(impacts, moduleImpact(newAPI, options, "variable", name, "default_removed", domain.SeverityHigh, "Input variable "+name+" no longer has a default value.", nil))
		}
		if oldVariable.Type != newVariable.Type {
			impacts = append(impacts, moduleImpact(newAPI, options, "variable", name, "type_changed", domain.SeverityHigh, "Input variable "+name+" type changed.", nil))
		}
	}
	for name, newVariable := range newAPI.Variables {
		if _, ok := oldAPI.Variables[name]; ok || !newVariable.Required {
			continue
		}
		impacts = append(impacts, moduleImpact(newAPI, options, "variable", name, "added_required", domain.SeverityHigh, "Required input variable "+name+" was added to module API.", nil))
	}
	return impacts
}

func compareOutputs(oldAPI, newAPI API, options DiffOptions, references map[string][]domain.SourceLocation) []domain.Impact {
	var impacts []domain.Impact
	moduleName := trimModulePrefix(options.ModuleCall)
	for name := range oldAPI.Outputs {
		if _, ok := newAPI.Outputs[name]; ok {
			continue
		}
		refs := references[moduleName+"."+name]
		severity := domain.SeverityMedium
		if len(refs) > 0 {
			severity = domain.SeverityHigh
		}
		impacts = append(impacts, moduleImpact(newAPI, options, "output", name, "removed", severity, "Output "+name+" was removed from module API.", refs))
	}
	return impacts
}

func compareProviderRequirements(oldAPI, newAPI API, options DiffOptions) []domain.Impact {
	var impacts []domain.Impact
	for name, oldProvider := range oldAPI.RequiredProviders {
		newProvider, ok := newAPI.RequiredProviders[name]
		if !ok || oldProvider.VersionConstraint == newProvider.VersionConstraint {
			continue
		}
		impacts = append(impacts, moduleImpact(newAPI, options, "required_provider", name, "constraint_changed", domain.SeverityMedium, "Required provider "+name+" constraint changed.", nil))
	}
	if oldAPI.RequiredVersion != "" && newAPI.RequiredVersion != "" && oldAPI.RequiredVersion != newAPI.RequiredVersion {
		impacts = append(impacts, moduleImpact(newAPI, options, "required_version", "terraform", "constraint_changed", domain.SeverityMedium, "Terraform required_version changed.", nil))
	}
	return impacts
}

func moduleImpact(api API, options DiffOptions, objectKind, name, changeType string, severity domain.Severity, message string, references []domain.SourceLocation) domain.Impact {
	confidence := domain.ConfidenceMedium
	if len(references) > 0 {
		confidence = domain.ConfidenceHigh
	}
	return domain.Impact{
		WorkspaceID:        options.WorkspaceID,
		CandidateIDs:       options.CandidateIDs,
		Kind:               "module_api",
		ModuleSource:       api.Module,
		FromVersion:        options.FromVersion,
		ToVersion:          options.ToVersion,
		ObjectKind:         objectKind,
		Name:               name,
		ChangeType:         changeType,
		Severity:           severity,
		Confidence:         confidence,
		ConsumerReferences: references,
		RiskScore:          domain.RiskScore(severity, confidence, options.WorkspaceCriticality, max(len(references), 1)),
		Message:            message,
		RecommendedActions: []string{"module changelog と migration guide を確認する", "consumer 側の module arguments / output references を更新する"},
	}
}

func moduleOutputReferences(model hclrefs.Model) map[string][]domain.SourceLocation {
	refs := map[string][]domain.SourceLocation{}
	for _, output := range model.Outputs {
		for _, ref := range output.References {
			if len(ref) > 7 && ref[:7] == "module." {
				key := ref[7:]
				refs[key] = append(refs[key], domain.SourceLocation{File: output.File, Line: output.Line})
			}
		}
	}
	for _, resource := range model.Resources {
		for _, ref := range resource.References {
			if len(ref) > 7 && ref[:7] == "module." {
				key := ref[7:]
				refs[key] = append(refs[key], domain.SourceLocation{File: resource.File, Line: resource.Line})
			}
		}
	}
	return refs
}

func trimModulePrefix(value string) string {
	if len(value) > 7 && value[:7] == "module." {
		return value[7:]
	}
	return value
}

func DebugJSON(api API) string {
	bytes, _ := json.MarshalIndent(api, "", "  ")
	return string(bytes)
}
