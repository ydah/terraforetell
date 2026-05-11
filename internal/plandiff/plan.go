package plandiff

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	tfjson "github.com/hashicorp/terraform-json"
	"github.com/ydah/terraforetell/internal/domain"
)

type ResourceChange struct {
	Address          string     `json:"address"`
	PreviousAddress  string     `json:"previous_address,omitempty"`
	ModuleAddress    string     `json:"module_address,omitempty"`
	Mode             string     `json:"mode,omitempty"`
	Type             string     `json:"type,omitempty"`
	ProviderName     string     `json:"provider_name,omitempty"`
	Actions          []string   `json:"actions"`
	ReplacePaths     [][]string `json:"replace_paths,omitempty"`
	BeforeHash       string     `json:"before_hash"`
	AfterHash        string     `json:"after_hash"`
	ChangedAttrs     []string   `json:"changed_attributes"`
	SensitivePaths   [][]string `json:"sensitive_paths,omitempty"`
	UnknownPaths     [][]string `json:"unknown_paths,omitempty"`
	UnknownPathCount int        `json:"unknown_path_count"`
}

type NormalizedPlan struct {
	WorkspaceID      string           `json:"workspace_id"`
	TerraformVersion string           `json:"terraform_version,omitempty"`
	FormatVersion    string           `json:"format_version,omitempty"`
	Errored          bool             `json:"errored"`
	Resources        []ResourceChange `json:"resources"`
	UnknownResources int              `json:"unknown_resources"`
	UnknownPathCount int              `json:"unknown_path_count"`
}

type rawPlan struct {
	FormatVersion    string `json:"format_version"`
	TerraformVersion string `json:"terraform_version"`
	Errored          bool   `json:"errored"`
	ResourceChanges  []struct {
		Address         string `json:"address"`
		PreviousAddress string `json:"previous_address"`
		ModuleAddress   string `json:"module_address"`
		Mode            string `json:"mode"`
		Type            string `json:"type"`
		ProviderName    string `json:"provider_name"`
		Change          struct {
			Actions         []string        `json:"actions"`
			Before          map[string]any  `json:"before"`
			After           map[string]any  `json:"after"`
			BeforeSensitive map[string]any  `json:"before_sensitive"`
			AfterSensitive  map[string]any  `json:"after_sensitive"`
			AfterUnknown    map[string]any  `json:"after_unknown"`
			ReplacePaths    [][]interface{} `json:"replace_paths"`
		} `json:"change"`
	} `json:"resource_changes"`
}

type NormalizeOptions struct {
	WorkspaceID       string
	IgnorePaths       []string
	SensitivePatterns []string
}

func NormalizeFile(path string, options NormalizeOptions) (NormalizedPlan, error) {
	bytes, err := os.ReadFile(path)
	if err != nil {
		return NormalizedPlan{}, err
	}
	var plan rawPlan
	if err := json.Unmarshal(bytes, &plan); err != nil {
		return NormalizedPlan{}, err
	}
	var typedPlan tfjson.Plan
	if err := json.Unmarshal(bytes, &typedPlan); err == nil {
		if plan.FormatVersion == "" {
			plan.FormatVersion = typedPlan.FormatVersion
		}
		if plan.TerraformVersion == "" {
			plan.TerraformVersion = typedPlan.TerraformVersion
		}
	}
	return Normalize(plan, options), nil
}

func Normalize(plan rawPlan, options NormalizeOptions) NormalizedPlan {
	resources := make([]ResourceChange, 0, len(plan.ResourceChanges))
	ignore := toSet(options.IgnorePaths)
	for _, change := range plan.ResourceChanges {
		before := redact(change.Change.Before, change.Change.BeforeSensitive, nil, options.SensitivePatterns, "")
		after := redact(change.Change.After, change.Change.AfterSensitive, change.Change.AfterUnknown, options.SensitivePatterns, "")
		unknownPaths := collectTruePaths(change.Change.AfterUnknown, nil)
		resource := ResourceChange{
			Address:          change.Address,
			PreviousAddress:  change.PreviousAddress,
			ModuleAddress:    change.ModuleAddress,
			Mode:             change.Mode,
			Type:             change.Type,
			ProviderName:     change.ProviderName,
			Actions:          defaultActions(change.Change.Actions),
			ReplacePaths:     normalizeReplacePaths(change.Change.ReplacePaths),
			BeforeHash:       stableHash(before),
			AfterHash:        stableHash(after),
			ChangedAttrs:     changedTopLevel(before, after, ignore),
			SensitivePaths:   append(collectTruePaths(change.Change.BeforeSensitive, nil), collectTruePaths(change.Change.AfterSensitive, nil)...),
			UnknownPaths:     unknownPaths,
			UnknownPathCount: len(unknownPaths),
		}
		resources = append(resources, resource)
	}
	normalized := NormalizedPlan{
		WorkspaceID:      valueOr(options.WorkspaceID, "unknown"),
		TerraformVersion: plan.TerraformVersion,
		FormatVersion:    plan.FormatVersion,
		Errored:          plan.Errored,
		Resources:        resources,
	}
	for _, resource := range resources {
		if resource.UnknownPathCount > 0 {
			normalized.UnknownResources++
			normalized.UnknownPathCount += resource.UnknownPathCount
		}
	}
	return normalized
}

func Compare(base, target NormalizedPlan, workspaceID, criticality string, candidateIDs []string) []domain.Impact {
	baseByAddress := map[string]ResourceChange{}
	for _, resource := range base.Resources {
		baseByAddress[resource.Address] = resource
	}
	var impacts []domain.Impact
	for _, resource := range target.Resources {
		targetKind := ActionKind(resource.Actions)
		if targetKind == "no-op" {
			continue
		}
		if targetKind == "update" && len(resource.ChangedAttrs) == 0 {
			continue
		}
		baseResource := baseByAddress[resource.Address]
		baseKind := ActionKind(baseResource.Actions)
		if actionRank(targetKind) <= actionRank(baseKind) {
			continue
		}
		severity := domain.ActionSeverity(targetKind, criticality)
		impacts = append(impacts, domain.Impact{
			WorkspaceID:       workspaceID,
			CandidateIDs:      candidateIDs,
			Kind:              "plan_" + targetKind,
			Severity:          severity,
			Confidence:        domain.ConfidenceHigh,
			ResourceAddress:   resource.Address,
			ResourceType:      resource.Type,
			ActionsBefore:     defaultActions(baseResource.Actions),
			ActionsAfter:      resource.Actions,
			ReplacePaths:      resource.ReplacePaths,
			ChangedAttributes: resource.ChangedAttrs,
			RiskScore:         domain.RiskScore(severity, domain.ConfidenceHigh, criticality, 1),
			Message:           planMessage(resource, targetKind),
			RecommendedActions: []string{
				"destructive action が許可されているか確認する",
				"replace_paths と provider migration guide を照合する",
			},
		})
	}
	return impacts
}

func UnknownImpacts(target NormalizedPlan, workspaceID, criticality string, maxUnknown int, candidateIDs []string) []domain.Impact {
	if target.UnknownResources <= maxUnknown {
		return nil
	}
	severity := domain.SeverityMedium
	if criticality == "critical" {
		severity = domain.SeverityHigh
	}
	return []domain.Impact{{
		WorkspaceID:        workspaceID,
		CandidateIDs:       candidateIDs,
		Kind:               "plan_unknowns",
		Severity:           severity,
		Confidence:         domain.ConfidenceLow,
		AffectedResources:  target.UnknownResources,
		UnknownPathCount:   target.UnknownPathCount,
		RiskScore:          domain.RiskScore(severity, domain.ConfidenceLow, criticality, target.UnknownResources),
		Message:            fmt.Sprintf("%d resources contain unknown target values, above policy threshold %d.", target.UnknownResources, maxUnknown),
		RecommendedActions: []string{"unknown values が provider upgrade による計算値変更か確認する"},
	}}
}

func ActionKind(actions []string) string {
	values := toSet(actions)
	if values["delete"] && values["create"] {
		return "replace"
	}
	if values["delete"] {
		return "delete"
	}
	if values["update"] {
		return "update"
	}
	if values["create"] {
		return "create"
	}
	if values["read"] {
		return "read"
	}
	return "no-op"
}

func actionRank(kind string) int {
	switch kind {
	case "read":
		return 1
	case "create":
		return 2
	case "update":
		return 3
	case "delete":
		return 4
	case "replace":
		return 5
	default:
		return 0
	}
}

func redact(value, sensitive, unknown map[string]any, patterns []string, key string) any {
	if matchesPattern(key, patterns) || isTrue(sensitive) {
		return "<sensitive>"
	}
	if isTrue(unknown) {
		return "<unknown>"
	}
	if value == nil {
		return nil
	}
	result := map[string]any{}
	for childKey, child := range value {
		childValue, _ := child.(map[string]any)
		childSensitive, _ := sensitive[childKey].(map[string]any)
		childUnknown, _ := unknown[childKey].(map[string]any)
		if childValue == nil {
			if matchesPattern(childKey, patterns) || sensitive[childKey] == true {
				result[childKey] = "<sensitive>"
			} else if unknown[childKey] == true {
				result[childKey] = "<unknown>"
			} else {
				result[childKey] = child
			}
			continue
		}
		result[childKey] = redact(childValue, childSensitive, childUnknown, patterns, childKey)
	}
	return result
}

func collectTruePaths(value map[string]any, prefix []string) [][]string {
	var paths [][]string
	for key, child := range value {
		next := append(append([]string{}, prefix...), key)
		if child == true {
			paths = append(paths, next)
			continue
		}
		if nested, ok := child.(map[string]any); ok {
			paths = append(paths, collectTruePaths(nested, next)...)
		}
	}
	return paths
}

func changedTopLevel(before, after any, ignore map[string]bool) []string {
	beforeMap, _ := before.(map[string]any)
	afterMap, _ := after.(map[string]any)
	keys := map[string]bool{}
	for key := range beforeMap {
		keys[key] = true
	}
	for key := range afterMap {
		keys[key] = true
	}
	var changed []string
	for key := range keys {
		if ignore[key] {
			continue
		}
		if sameAfterIgnoring(beforeMap[key], afterMap[key], key, ignore) {
			continue
		}
		changed = append(changed, key)
	}
	sort.Strings(changed)
	return changed
}

func sameAfterIgnoring(left, right any, path string, ignore map[string]bool) bool {
	if ignore[path] {
		return true
	}
	leftMap, leftIsMap := left.(map[string]any)
	rightMap, rightIsMap := right.(map[string]any)
	if !leftIsMap || !rightIsMap {
		return sameJSON(left, right)
	}
	keys := map[string]bool{}
	for key := range leftMap {
		keys[key] = true
	}
	for key := range rightMap {
		keys[key] = true
	}
	for key := range keys {
		if !sameAfterIgnoring(leftMap[key], rightMap[key], path+"."+key, ignore) {
			return false
		}
	}
	return true
}

func sameJSON(left, right any) bool {
	leftBytes, _ := json.Marshal(left)
	rightBytes, _ := json.Marshal(right)
	return string(leftBytes) == string(rightBytes)
}

func stableHash(value any) string {
	bytes, _ := json.Marshal(value)
	hash := sha256.Sum256(bytes)
	return "sha256:" + hex.EncodeToString(hash[:])
}

func normalizeReplacePaths(paths [][]interface{}) [][]string {
	normalized := make([][]string, 0, len(paths))
	for _, path := range paths {
		parts := make([]string, 0, len(path))
		for _, part := range path {
			parts = append(parts, fmt.Sprint(part))
		}
		normalized = append(normalized, parts)
	}
	return normalized
}

func defaultActions(actions []string) []string {
	if len(actions) == 0 {
		return []string{"no-op"}
	}
	return actions
}

func planMessage(resource ResourceChange, kind string) string {
	if kind == "replace" && len(resource.ReplacePaths) > 0 {
		paths := make([]string, 0, len(resource.ReplacePaths))
		for _, path := range resource.ReplacePaths {
			paths = append(paths, strings.Join(path, "."))
		}
		return fmt.Sprintf("%s is planned for replacement because of %s.", resource.Address, strings.Join(paths, ", "))
	}
	return fmt.Sprintf("%s has a new %s action in the target plan.", resource.Address, kind)
}

func toSet(values []string) map[string]bool {
	set := map[string]bool{}
	for _, value := range values {
		set[value] = true
	}
	return set
}

func isTrue(value any) bool {
	boolean, ok := value.(bool)
	return ok && boolean
}

func matchesPattern(key string, patterns []string) bool {
	for _, pattern := range patterns {
		if strings.Contains(strings.ToLower(key), strings.Trim(strings.TrimPrefix(strings.ToLower(pattern), "(?i)"), ".*")) {
			return true
		}
	}
	return false
}

func valueOr(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
