package codemod

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ydah/terraforetell/internal/domain"
	"github.com/ydah/terraforetell/internal/report"
	"gopkg.in/yaml.v3"
)

type Rulepack struct {
	Version  int    `yaml:"version" json:"version"`
	Provider string `yaml:"provider" json:"provider"`
	Rules    []Rule `yaml:"rules" json:"rules"`
}

type Rule struct {
	ID           string  `yaml:"id" json:"id"`
	ResourceType string  `yaml:"resource_type" json:"resource_type"`
	ChangeType   string  `yaml:"change_type" json:"change_type"`
	Match        Match   `yaml:"match" json:"match"`
	Codemod      Codemod `yaml:"codemod" json:"codemod"`
}

type Match struct {
	AttributeExists string `yaml:"attribute_exists" json:"attribute_exists"`
}

type Codemod struct {
	Type  string `yaml:"type" json:"type"`
	From  string `yaml:"from" json:"from"`
	To    string `yaml:"to" json:"to"`
	Value any    `yaml:"value" json:"value"`
}

type Patch struct {
	RuleID      string
	File        string
	Line        int
	Before      *string
	After       *string
	BeforeLines []string
	AfterLines  []string
}

type block struct {
	Type   string
	Labels []string
	Open   int
	Close  int
}

func Suggest(rep report.Report, rulepackPaths []string, hclRoot string) ([]Patch, error) {
	rulepacks, err := loadRulepacks(rulepackPaths)
	if err != nil {
		return nil, err
	}
	var patches []Patch
	for _, impact := range rep.Impacts {
		if impact.Kind != "provider_schema" {
			continue
		}
		rule := findRule(rulepacks, impact)
		if rule == nil {
			continue
		}
		if rule.Codemod.Type != "rename_attribute" && rule.Codemod.Type != "remove_attribute" && rule.Codemod.Type != "set_attribute" {
			continue
		}
		for _, usage := range impact.UsedBy {
			filePath := filepath.Join(hclRoot, usage.File)
			if _, err := os.Stat(filePath); err != nil {
				continue
			}
			from := rule.Codemod.From
			if from == "" && len(impact.AttributePath) > 0 {
				from = impact.AttributePath[len(impact.AttributePath)-1]
			}
			patch, ok, err := attributePatch(rule.Codemod.Type, filePath, usage.File, from, rule.Codemod.To, rule.Codemod.Value, usage.Address)
			if err != nil {
				return nil, err
			}
			if ok {
				patch.RuleID = rule.ID
				patches = append(patches, patch)
			}
		}
	}
	return patches, nil
}

func RenderUnifiedDiff(patches []Patch) string {
	var lines []string
	for _, patch := range patches {
		lines = append(lines, "diff --git a/"+patch.File+" b/"+patch.File)
		lines = append(lines, "--- a/"+patch.File)
		lines = append(lines, "+++ b/"+patch.File)
		if patch.BeforeLines != nil && patch.AfterLines != nil {
			lines = append(lines, fmt.Sprintf("@@ -1,%d +1,%d @@", len(patch.BeforeLines), len(patch.AfterLines)))
			for _, line := range patch.BeforeLines {
				lines = append(lines, "-"+line)
			}
			for _, line := range patch.AfterLines {
				lines = append(lines, "+"+line)
			}
			continue
		}
		beforeCount := 1
		afterCount := 1
		if patch.Before == nil {
			beforeCount = 0
		}
		if patch.After == nil {
			afterCount = 0
		}
		lines = append(lines, fmt.Sprintf("@@ -%d,%d +%d,%d @@", patch.Line, beforeCount, patch.Line, afterCount))
		if patch.Before != nil {
			lines = append(lines, "-"+*patch.Before)
		}
		if patch.After != nil {
			lines = append(lines, "+"+*patch.After)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

func WritePatchFile(path string, patches []Patch) error {
	return os.WriteFile(path, []byte(RenderUnifiedDiff(patches)), 0o644)
}

func loadRulepacks(paths []string) ([]Rulepack, error) {
	var packs []Rulepack
	for _, path := range paths {
		if _, err := os.Stat(path); err != nil {
			continue
		}
		bytes, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var pack Rulepack
		if err := yaml.Unmarshal(bytes, &pack); err != nil {
			return nil, err
		}
		if pack.Version == 0 {
			pack.Version = 1
		}
		packs = append(packs, pack)
	}
	return packs, nil
}

func findRule(rulepacks []Rulepack, impact domain.Impact) *Rule {
	for packIndex := range rulepacks {
		pack := &rulepacks[packIndex]
		if pack.Provider != "" && pack.Provider != impact.Provider {
			continue
		}
		for ruleIndex := range pack.Rules {
			rule := &pack.Rules[ruleIndex]
			if rule.ResourceType != "" && rule.ResourceType != impact.ResourceType {
				continue
			}
			if rule.ChangeType != "" && rule.ChangeType != impact.ChangeType {
				continue
			}
			if rule.Match.AttributeExists != "" && (len(impact.AttributePath) == 0 || rule.Match.AttributeExists != impact.AttributePath[len(impact.AttributePath)-1]) {
				continue
			}
			return rule
		}
	}
	return nil
}

func attributePatch(kind, filePath, relativeFile, from, to string, value any, targetAddress string) (Patch, bool, error) {
	if strings.HasSuffix(filePath, ".tf.json") {
		return terraformJSONAttributePatch(kind, filePath, relativeFile, from, to, value, targetAddress)
	}
	return hclAttributePatch(kind, filePath, relativeFile, from, to, value, targetAddress)
}

func hclAttributePatch(kind, filePath, relativeFile, from, to string, value any, targetAddress string) (Patch, bool, error) {
	if from == "" && kind != "set_attribute" {
		return Patch{}, false, nil
	}
	if kind == "rename_attribute" && to == "" {
		return Patch{}, false, nil
	}
	if kind == "set_attribute" && (to == "" || value == nil) {
		return Patch{}, false, nil
	}
	sourceBytes, err := os.ReadFile(filePath)
	if err != nil {
		return Patch{}, false, err
	}
	source := string(sourceBytes)
	target := findTargetBlock(source, targetAddress)
	if target == nil {
		return Patch{}, false, nil
	}
	lines := strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n")
	startLine := strings.Count(source[:target.Open+1], "\n")
	endLine := strings.Count(source[:target.Close], "\n")
	if kind == "set_attribute" {
		indent := indentationForBlock(lines, startLine)
		after := indent + to + " = " + formatHCLValue(value)
		return Patch{File: relativeFile, Line: startLine + 1, After: &after}, true, nil
	}
	pattern := regexp.MustCompile(`^(\s*)` + regexp.QuoteMeta(from) + `(\s*=.*)$`)
	for index := startLine; index < endLine && index < len(lines); index++ {
		line := lines[index]
		match := pattern.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		if kind == "remove_attribute" {
			before := line
			return Patch{File: relativeFile, Line: index + 1, Before: &before}, true, nil
		}
		before := line
		after := match[1] + to + match[2]
		return Patch{File: relativeFile, Line: index + 1, Before: &before, After: &after}, true, nil
	}
	return Patch{}, false, nil
}

func terraformJSONAttributePatch(kind, filePath, relativeFile, from, to string, value any, targetAddress string) (Patch, bool, error) {
	beforeBytes, err := os.ReadFile(filePath)
	if err != nil {
		return Patch{}, false, err
	}
	var document map[string]any
	if err := json.Unmarshal(beforeBytes, &document); err != nil {
		return Patch{}, false, err
	}
	target := findTerraformJSONTarget(document, targetAddress)
	if target == nil {
		return Patch{}, false, nil
	}
	switch kind {
	case "rename_attribute":
		if from == "" || to == "" {
			return Patch{}, false, nil
		}
		existing, ok := target[from]
		if !ok {
			return Patch{}, false, nil
		}
		target[to] = existing
		delete(target, from)
	case "remove_attribute":
		if from == "" {
			return Patch{}, false, nil
		}
		if _, ok := target[from]; !ok {
			return Patch{}, false, nil
		}
		delete(target, from)
	case "set_attribute":
		if to == "" || value == nil {
			return Patch{}, false, nil
		}
		target[to] = value
	}
	afterBytes, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return Patch{}, false, err
	}
	afterBytes = append(afterBytes, '\n')
	before := string(beforeBytes)
	after := string(afterBytes)
	if before == after {
		return Patch{}, false, nil
	}
	return Patch{
		File:        relativeFile,
		BeforeLines: splitNoFinalNewline(before),
		AfterLines:  splitNoFinalNewline(after),
	}, true, nil
}

var blockPattern = regexp.MustCompile(`(?m)^\s*(resource|data)\s+"([^"]+)"\s+"([^"]+)"\s*\{`)

func findTargetBlock(source, targetAddress string) *block {
	var blocks []block
	for _, match := range blockPattern.FindAllStringSubmatchIndex(source, -1) {
		open := match[1] - 1
		close := findMatchingBrace(source, open)
		if close == -1 {
			continue
		}
		blocks = append(blocks, block{
			Type:   source[match[2]:match[3]],
			Labels: []string{source[match[4]:match[5]], source[match[6]:match[7]]},
			Open:   open,
			Close:  close,
		})
	}
	if targetAddress == "" {
		if len(blocks) == 0 {
			return nil
		}
		return &blocks[0]
	}
	for i := range blocks {
		candidate := blocks[i]
		address := candidate.Labels[0] + "." + candidate.Labels[1]
		if candidate.Type == "data" {
			address = "data." + address
		}
		if address == targetAddress {
			return &blocks[i]
		}
	}
	return nil
}

func findMatchingBrace(source string, open int) int {
	depth := 0
	for index := open; index < len(source); index++ {
		switch source[index] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return index
			}
		}
	}
	return -1
}

func findTerraformJSONTarget(document map[string]any, targetAddress string) map[string]any {
	if targetAddress == "" {
		return firstTerraformJSONObject(document)
	}
	parts := strings.Split(targetAddress, ".")
	if len(parts) >= 3 && parts[0] == "data" {
		return nestedObject(document, "data", parts[1], parts[2])
	}
	if len(parts) >= 2 {
		return nestedObject(document, "resource", parts[0], parts[1])
	}
	return nil
}

func firstTerraformJSONObject(document map[string]any) map[string]any {
	for _, root := range []string{"resource", "data"} {
		rootMap, _ := document[root].(map[string]any)
		for _, byNameAny := range rootMap {
			byName, _ := byNameAny.(map[string]any)
			for _, objectAny := range byName {
				object, _ := objectAny.(map[string]any)
				if object != nil {
					return object
				}
			}
		}
	}
	return nil
}

func nestedObject(document map[string]any, keys ...string) map[string]any {
	var current any = document
	for _, key := range keys {
		object, _ := current.(map[string]any)
		if object == nil {
			return nil
		}
		current = object[key]
	}
	object, _ := current.(map[string]any)
	return object
}

func indentationForBlock(lines []string, startLine int) string {
	for _, line := range lines[startLine:min(startLine+5, len(lines))] {
		if regexp.MustCompile(`^\s+\S`).MatchString(line) {
			return regexp.MustCompile(`^\s*`).FindString(line)
		}
	}
	return "  "
}

func formatHCLValue(value any) string {
	switch typed := value.(type) {
	case bool:
		if typed {
			return "true"
		}
		return "false"
	case int, int64, float64:
		return fmt.Sprint(typed)
	case nil:
		return "null"
	default:
		bytes, _ := json.Marshal(fmt.Sprint(typed))
		return string(bytes)
	}
}

func splitNoFinalNewline(value string) []string {
	value = strings.TrimSuffix(strings.ReplaceAll(value, "\r\n", "\n"), "\n")
	if value == "" {
		return []string{}
	}
	return strings.Split(value, "\n")
}
