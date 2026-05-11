package schemadiff

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/ydah/terraforetell/internal/domain"
	"github.com/ydah/terraforetell/internal/hclrefs"
)

type schemaFile struct {
	ProviderSchemas map[string]providerSchema `json:"provider_schemas"`
}

type providerSchema struct {
	ResourceSchemas   map[string]typeSchema `json:"resource_schemas"`
	DataSourceSchemas map[string]typeSchema `json:"data_source_schemas"`
}

type typeSchema struct {
	Version int         `json:"version"`
	Block   blockSchema `json:"block"`
}

type blockSchema struct {
	Attributes map[string]attributeSchema `json:"attributes"`
	BlockTypes map[string]nestedBlock     `json:"block_types"`
}

type nestedBlock struct {
	NestingMode string      `json:"nesting_mode"`
	Block       blockSchema `json:"block"`
}

type attributeSchema struct {
	Type      any  `json:"type"`
	Required  bool `json:"required"`
	Optional  bool `json:"optional"`
	Computed  bool `json:"computed"`
	Sensitive bool `json:"sensitive"`
}

func DiffFiles(oldPath, newPath string, model hclrefs.Model, workspaceID, criticality string, candidateIDs []string) ([]domain.Impact, error) {
	oldSchema, err := readSchema(oldPath)
	if err != nil {
		return nil, err
	}
	newSchema, err := readSchema(newPath)
	if err != nil {
		return nil, err
	}
	return Diff(oldSchema, newSchema, model, workspaceID, criticality, candidateIDs), nil
}

func Diff(oldSchema, newSchema schemaFile, model hclrefs.Model, workspaceID, criticality string, candidateIDs []string) []domain.Impact {
	var impacts []domain.Impact
	resourceRefs := resourcesByType(model.Resources)
	dataRefs := resourcesByType(model.DataSources)
	for provider, oldProvider := range oldSchema.ProviderSchemas {
		newProvider, ok := newSchema.ProviderSchemas[provider]
		if !ok {
			impacts = append(impacts, impact(provider, "provider", provider, "type_removed", domain.SeverityCritical, nil, workspaceID, criticality, candidateIDs, "%s provider schema is missing in target schema.", provider))
			continue
		}
		impacts = append(impacts, diffTypeGroup(provider, "resource", oldProvider.ResourceSchemas, newProvider.ResourceSchemas, resourceRefs, workspaceID, criticality, candidateIDs)...)
		impacts = append(impacts, diffTypeGroup(provider, "data_source", oldProvider.DataSourceSchemas, newProvider.DataSourceSchemas, dataRefs, workspaceID, criticality, candidateIDs)...)
	}
	return impacts
}

func diffTypeGroup(provider, kind string, oldTypes, newTypes map[string]typeSchema, refs map[string][]hclrefs.Resource, workspaceID, criticality string, candidateIDs []string) []domain.Impact {
	var impacts []domain.Impact
	for typeName, oldType := range oldTypes {
		newType, ok := newTypes[typeName]
		usedBy := refs[typeName]
		if !ok {
			severity := domain.SeverityHigh
			if kind == "resource" {
				severity = domain.SeverityCritical
			}
			impacts = append(impacts, impact(provider, kind, typeName, "type_removed", severity, usedBy, workspaceID, criticality, candidateIDs, "%s %s is missing in target provider schema.", kind, typeName))
			continue
		}
		impacts = append(impacts, diffAttributes(provider, kind, typeName, oldType.Block.Attributes, newType.Block.Attributes, usedBy, workspaceID, criticality, candidateIDs)...)
		if oldType.Version != newType.Version {
			impacts = append(impacts, impact(provider, kind, typeName, "schema_version_changed", domain.SeverityInfo, usedBy, workspaceID, criticality, candidateIDs, "%s schema version changed from %d to %d.", typeName, oldType.Version, newType.Version))
		}
	}
	return impacts
}

func diffAttributes(provider, kind, typeName string, oldAttrs, newAttrs map[string]attributeSchema, usedBy []hclrefs.Resource, workspaceID, criticality string, candidateIDs []string) []domain.Impact {
	var impacts []domain.Impact
	for name, oldAttr := range oldAttrs {
		newAttr, ok := newAttrs[name]
		attrUsedBy := filterUsedByAttribute(usedBy, name)
		if !ok {
			impacts = append(impacts, attributeImpact(provider, kind, typeName, name, "attribute_removed", domain.SeverityHigh, attrUsedBy, workspaceID, criticality, candidateIDs, "%s.%s is missing in target provider schema.", typeName, name))
			continue
		}
		if !sameJSON(oldAttr.Type, newAttr.Type) {
			severity := domain.SeverityMedium
			if len(attrUsedBy) > 0 {
				severity = domain.SeverityHigh
			}
			impacts = append(impacts, attributeImpact(provider, kind, typeName, name, "attribute_type_changed", severity, attrUsedBy, workspaceID, criticality, candidateIDs, "%s.%s type changed.", typeName, name))
		}
		if oldAttr.Required != newAttr.Required {
			impacts = append(impacts, attributeImpact(provider, kind, typeName, name, "required_changed", domain.SeverityHigh, attrUsedBy, workspaceID, criticality, candidateIDs, "%s.%s required flag changed.", typeName, name))
		}
	}
	for name, newAttr := range newAttrs {
		if _, ok := oldAttrs[name]; ok || !newAttr.Required {
			continue
		}
		impacts = append(impacts, attributeImpact(provider, kind, typeName, name, "required_attribute_added", domain.SeverityHigh, filterUsedByAttribute(usedBy, name), workspaceID, criticality, candidateIDs, "%s.%s is newly required.", typeName, name))
	}
	return impacts
}

func impact(provider, kind, typeName, changeType string, severity domain.Severity, usedBy []hclrefs.Resource, workspaceID, criticality string, candidateIDs []string, format string, args ...any) domain.Impact {
	result := domain.Impact{
		WorkspaceID:        workspaceID,
		CandidateIDs:       candidateIDs,
		Kind:               "provider_schema",
		Provider:           provider,
		ChangeType:         changeType,
		Severity:           severity,
		Confidence:         confidence(usedBy),
		UsedBy:             sourceLocations(usedBy, ""),
		RiskScore:          domain.RiskScore(severity, confidence(usedBy), criticality, max(len(usedBy), 1)),
		Message:            fmt.Sprintf(format, args...),
		RecommendedActions: []string{"provider migration guide を確認する", "HCL の参照箇所と target plan diagnostics を照合する"},
	}
	if kind == "resource" {
		result.ResourceType = typeName
	} else if kind == "data_source" {
		result.DataSourceType = typeName
	}
	return result
}

func attributeImpact(provider, kind, typeName, attr, changeType string, severity domain.Severity, usedBy []hclrefs.Resource, workspaceID, criticality string, candidateIDs []string, format string, args ...any) domain.Impact {
	result := impact(provider, kind, typeName, changeType, severity, usedBy, workspaceID, criticality, candidateIDs, format, args...)
	result.AttributePath = []string{attr}
	result.UsedBy = sourceLocations(usedBy, attr)
	return result
}

func readSchema(path string) (schemaFile, error) {
	bytes, err := os.ReadFile(path)
	if err != nil {
		return schemaFile{}, err
	}
	var schema schemaFile
	return schema, json.Unmarshal(bytes, &schema)
}

func resourcesByType(resources []hclrefs.Resource) map[string][]hclrefs.Resource {
	result := map[string][]hclrefs.Resource{}
	for _, resource := range resources {
		result[resource.Type] = append(result[resource.Type], resource)
	}
	return result
}

func filterUsedByAttribute(resources []hclrefs.Resource, attr string) []hclrefs.Resource {
	var result []hclrefs.Resource
	for _, resource := range resources {
		for _, name := range resource.Attributes {
			if name == attr {
				result = append(result, resource)
				break
			}
		}
	}
	return result
}

func sourceLocations(resources []hclrefs.Resource, attr string) []domain.SourceLocation {
	locations := make([]domain.SourceLocation, 0, len(resources))
	for _, resource := range resources {
		line := resource.Line
		if attr != "" && resource.AttributeLines[attr] != 0 {
			line = resource.AttributeLines[attr]
		}
		locations = append(locations, domain.SourceLocation{File: resource.File, Line: line, Address: resource.Address})
	}
	return locations
}

func confidence(usedBy []hclrefs.Resource) domain.Confidence {
	if len(usedBy) > 0 {
		return domain.ConfidenceHigh
	}
	return domain.ConfidenceMedium
}

func sameJSON(left, right any) bool {
	leftBytes, _ := json.Marshal(left)
	rightBytes, _ := json.Marshal(right)
	return string(leftBytes) == string(rightBytes)
}
