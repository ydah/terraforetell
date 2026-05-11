package hclrefs

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/zclconf/go-cty/cty"
)

type Resource struct {
	Address        string
	Mode           string
	Type           string
	Name           string
	File           string
	Line           int
	Attributes     []string
	AttributeLines map[string]int
	References     []string
}

type Module struct {
	Address       string
	Name          string
	Source        string
	Version       string
	Ref           string
	File          string
	Line          int
	Arguments     []string
	ArgumentLines map[string]int
	References    []string
}

type Variable struct {
	Name          string
	File          string
	Line          int
	Type          string
	HasDefault    bool
	DefaultSource string
	Required      bool
	Nullable      bool
	Sensitive     bool
	Deprecated    string
	Validations   []Validation
}

type Validation struct {
	ConditionSource string `json:"condition_source"`
	ErrorMessage    string `json:"error_message"`
}

type Output struct {
	Name        string
	File        string
	Line        int
	ValueSource string
	Sensitive   bool
	References  []string
}

type ProviderRequirement struct {
	Name              string
	Source            string
	VersionConstraint string
	File              string
	Line              int
}

type Model struct {
	Resources         []Resource
	DataSources       []Resource
	Modules           []Module
	Variables         map[string]Variable
	Outputs           map[string]Output
	RequiredProviders map[string]ProviderRequirement
	RequiredVersion   string
}

func ParseRoot(root string) (Model, error) {
	model := newModel()
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == ".terraform" || entry.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".tf") && !strings.HasSuffix(path, ".tf.json") {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		parsed, err := ParseFile(path, filepath.ToSlash(relative))
		if err != nil {
			return err
		}
		model.Merge(parsed)
		return nil
	})
	return model, err
}

func ParseFile(path, relative string) (Model, error) {
	bytes, err := os.ReadFile(path)
	if err != nil {
		return Model{}, err
	}
	return ParseText(string(bytes), relative)
}

func ParseText(source, filename string) (Model, error) {
	parser := hclparse.NewParser()
	var file *hcl.File
	var diagnostics hcl.Diagnostics
	if strings.HasSuffix(filename, ".tf.json") {
		file, diagnostics = parser.ParseJSON([]byte(source), filename)
	} else {
		file, diagnostics = parser.ParseHCL([]byte(source), filename)
	}
	if diagnostics.HasErrors() {
		return Model{}, errors.New(diagnostics.Error())
	}
	return parseBody(file.Body, filename)
}

func parseBody(body hcl.Body, file string) (Model, error) {
	model := newModel()
	content, diagnostics := body.Content(&hcl.BodySchema{
		Blocks: []hcl.BlockHeaderSchema{
			{Type: "resource", LabelNames: []string{"type", "name"}},
			{Type: "data", LabelNames: []string{"type", "name"}},
			{Type: "module", LabelNames: []string{"name"}},
			{Type: "variable", LabelNames: []string{"name"}},
			{Type: "output", LabelNames: []string{"name"}},
			{Type: "terraform"},
		},
	})
	if diagnostics.HasErrors() {
		return model, errors.New(diagnostics.Error())
	}
	for _, block := range content.Blocks {
		switch block.Type {
		case "resource":
			model.Resources = append(model.Resources, parseResource(block, file, "managed"))
		case "data":
			model.DataSources = append(model.DataSources, parseResource(block, file, "data"))
		case "module":
			model.Modules = append(model.Modules, parseModule(block, file))
		case "variable":
			variable := parseVariable(block, file)
			model.Variables[variable.Name] = variable
		case "output":
			output := parseOutput(block, file)
			model.Outputs[output.Name] = output
		case "terraform":
			parseTerraform(block, file, &model)
		}
	}
	return model, nil
}

func parseResource(block *hcl.Block, file, mode string) Resource {
	attrs, _ := block.Body.JustAttributes()
	attributeNames := sortedKeys(attrs)
	attributeLines := map[string]int{}
	for name, attr := range attrs {
		attributeLines[name] = attr.Range.Start.Line
	}
	prefix := ""
	if mode == "data" {
		prefix = "data."
	}
	return Resource{
		Address:        fmt.Sprintf("%s%s.%s", prefix, block.Labels[0], block.Labels[1]),
		Mode:           mode,
		Type:           block.Labels[0],
		Name:           block.Labels[1],
		File:           file,
		Line:           block.DefRange.Start.Line,
		Attributes:     attributeNames,
		AttributeLines: attributeLines,
		References:     expressionReferences(attrs),
	}
}

func parseModule(block *hcl.Block, file string) Module {
	attrs, _ := block.Body.JustAttributes()
	source := stringValue(attrs["source"])
	version := stringValue(attrs["version"])
	return Module{
		Address:       "module." + block.Labels[0],
		Name:          block.Labels[0],
		Source:        source,
		Version:       version,
		Ref:           refFromSource(source),
		File:          file,
		Line:          block.DefRange.Start.Line,
		Arguments:     sortedKeys(attrs),
		ArgumentLines: attributeLines(attrs),
		References:    expressionReferences(attrs),
	}
}

func parseVariable(block *hcl.Block, file string) Variable {
	attrs, _ := block.Body.JustAttributes()
	_, hasDefault := attrs["default"]
	return Variable{
		Name:          block.Labels[0],
		File:          file,
		Line:          block.DefRange.Start.Line,
		Type:          expressionSource(attrs["type"]),
		HasDefault:    hasDefault,
		DefaultSource: expressionSource(attrs["default"]),
		Required:      !hasDefault,
		Nullable:      boolValue(attrs["nullable"], true),
		Sensitive:     boolValue(attrs["sensitive"], false),
		Deprecated:    stringValue(attrs["deprecated"]),
		Validations:   parseValidations(block.Body),
	}
}

func parseOutput(block *hcl.Block, file string) Output {
	attrs, _ := block.Body.JustAttributes()
	return Output{
		Name:        block.Labels[0],
		File:        file,
		Line:        block.DefRange.Start.Line,
		ValueSource: expressionSource(attrs["value"]),
		Sensitive:   boolValue(attrs["sensitive"], false),
		References:  expressionReferences(map[string]*hcl.Attribute{"value": attrs["value"]}),
	}
}

func parseTerraform(block *hcl.Block, file string, model *Model) {
	attrs, _ := block.Body.JustAttributes()
	if attr, ok := attrs["required_version"]; ok {
		model.RequiredVersion = stringValue(attr)
	}
	content, _ := block.Body.Content(&hcl.BodySchema{
		Blocks: []hcl.BlockHeaderSchema{{Type: "required_providers"}},
	})
	for _, required := range content.Blocks {
		requiredAttrs, _ := required.Body.JustAttributes()
		for name, attr := range requiredAttrs {
			model.RequiredProviders[name] = providerRequirement(name, attr, file)
		}
	}
}

func parseValidations(body hcl.Body) []Validation {
	content, _ := body.Content(&hcl.BodySchema{Blocks: []hcl.BlockHeaderSchema{{Type: "validation"}}})
	validations := make([]Validation, 0, len(content.Blocks))
	for _, block := range content.Blocks {
		attrs, _ := block.Body.JustAttributes()
		validations = append(validations, Validation{
			ConditionSource: expressionSource(attrs["condition"]),
			ErrorMessage:    stringValue(attrs["error_message"]),
		})
	}
	return validations
}

func providerRequirement(name string, attr *hcl.Attribute, file string) ProviderRequirement {
	requirement := ProviderRequirement{Name: name, Source: normalizeProviderSource(name), File: file, Line: attr.Range.Start.Line}
	value, diagnostics := attr.Expr.Value(nil)
	if diagnostics.HasErrors() {
		return requirement
	}
	if value.Type() == cty.String {
		requirement.VersionConstraint = value.AsString()
		return requirement
	}
	if value.Type().IsObjectType() || value.Type().IsMapType() {
		values := value.AsValueMap()
		if source, ok := values["source"]; ok && source.Type() == cty.String {
			requirement.Source = normalizeProviderSource(source.AsString())
		}
		if version, ok := values["version"]; ok && version.Type() == cty.String {
			requirement.VersionConstraint = version.AsString()
		}
	}
	return requirement
}

func (model *Model) Merge(other Model) {
	model.Resources = append(model.Resources, other.Resources...)
	model.DataSources = append(model.DataSources, other.DataSources...)
	model.Modules = append(model.Modules, other.Modules...)
	for name, variable := range other.Variables {
		model.Variables[name] = variable
	}
	for name, output := range other.Outputs {
		model.Outputs[name] = output
	}
	for name, provider := range other.RequiredProviders {
		model.RequiredProviders[name] = provider
	}
	if other.RequiredVersion != "" {
		model.RequiredVersion = other.RequiredVersion
	}
}

func newModel() Model {
	return Model{
		Variables:         map[string]Variable{},
		Outputs:           map[string]Output{},
		RequiredProviders: map[string]ProviderRequirement{},
	}
}

func sortedKeys(attrs map[string]*hcl.Attribute) []string {
	keys := make([]string, 0, len(attrs))
	for key := range attrs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func attributeLines(attrs map[string]*hcl.Attribute) map[string]int {
	lines := map[string]int{}
	for name, attr := range attrs {
		lines[name] = attr.Range.Start.Line
	}
	return lines
}

func expressionReferences(attrs map[string]*hcl.Attribute) []string {
	seen := map[string]bool{}
	for _, attr := range attrs {
		if attr == nil {
			continue
		}
		for _, traversal := range attr.Expr.Variables() {
			seen[traversal.RootName()] = true
			seen[traversalToString(traversal)] = true
		}
	}
	refs := make([]string, 0, len(seen))
	for ref := range seen {
		refs = append(refs, ref)
	}
	sort.Strings(refs)
	return refs
}

func traversalToString(traversal hcl.Traversal) string {
	parts := make([]string, 0, len(traversal))
	for _, traverser := range traversal {
		switch typed := traverser.(type) {
		case hcl.TraverseRoot:
			parts = append(parts, typed.Name)
		case hcl.TraverseAttr:
			parts = append(parts, typed.Name)
		}
	}
	return strings.Join(parts, ".")
}

func stringValue(attr *hcl.Attribute) string {
	if attr == nil {
		return ""
	}
	value, diagnostics := attr.Expr.Value(nil)
	if diagnostics.HasErrors() || value.Type() != cty.String {
		return ""
	}
	return value.AsString()
}

func boolValue(attr *hcl.Attribute, fallback bool) bool {
	if attr == nil {
		return fallback
	}
	value, diagnostics := attr.Expr.Value(nil)
	if diagnostics.HasErrors() || value.Type() != cty.Bool {
		return fallback
	}
	return value.True()
}

func expressionSource(attr *hcl.Attribute) string {
	if attr == nil {
		return ""
	}
	if keyword := hcl.ExprAsKeyword(attr.Expr); keyword != "" {
		return keyword
	}
	value, diagnostics := attr.Expr.Value(nil)
	if !diagnostics.HasErrors() {
		switch {
		case value.Type() == cty.String:
			return value.AsString()
		case value.Type() == cty.Bool:
			if value.True() {
				return "true"
			}
			return "false"
		}
	}
	return attr.Expr.Range().String()
}

func normalizeProviderSource(source string) string {
	if strings.HasPrefix(source, "registry.terraform.io/") {
		return source
	}
	if strings.Count(source, "/") == 1 {
		return "registry.terraform.io/" + source
	}
	return source
}

func refFromSource(source string) string {
	parts := strings.SplitN(source, "?", 2)
	if len(parts) != 2 {
		return ""
	}
	for _, pair := range strings.Split(parts[1], "&") {
		keyValue := strings.SplitN(pair, "=", 2)
		if len(keyValue) == 2 && keyValue[0] == "ref" {
			return keyValue[1]
		}
	}
	return ""
}

func DebugJSON(model Model) string {
	bytes, _ := json.MarshalIndent(model, "", "  ")
	return string(bytes)
}
