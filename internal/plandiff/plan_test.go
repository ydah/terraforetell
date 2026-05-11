package plandiff

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCompareDetectsReplacement(t *testing.T) {
	base, err := NormalizeFile(fixture("plan", "base.json"), NormalizeOptions{WorkspaceID: "prod"})
	if err != nil {
		t.Fatal(err)
	}
	target, err := NormalizeFile(fixture("plan", "head.json"), NormalizeOptions{WorkspaceID: "prod"})
	if err != nil {
		t.Fatal(err)
	}
	impacts := Compare(base, target, "prod", "critical", nil)
	if len(impacts) != 1 {
		t.Fatalf("impacts = %d, want 1", len(impacts))
	}
	if impacts[0].Kind != "plan_replace" || impacts[0].Severity != "critical" {
		t.Fatalf("unexpected impact: %#v", impacts[0])
	}
	if strings.Contains(target.Resources[0].AfterHash, "new") {
		t.Fatalf("hash leaked sensitive value")
	}
}

func TestUnknownImpacts(t *testing.T) {
	target, err := NormalizeFile(fixture("plan", "head.json"), NormalizeOptions{WorkspaceID: "prod"})
	if err != nil {
		t.Fatal(err)
	}
	impacts := UnknownImpacts(target, "prod", "critical", 0, nil)
	if len(impacts) != 1 {
		t.Fatalf("unknown impacts = %d, want 1", len(impacts))
	}
	if impacts[0].Kind != "plan_unknowns" {
		t.Fatalf("kind = %s", impacts[0].Kind)
	}
}

func TestNormalizeIgnoresNestedTagNoise(t *testing.T) {
	plan := rawPlan{ResourceChanges: []struct {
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
	}{
		{
			Address: "aws_s3_bucket.logs",
			Mode:    "managed",
			Type:    "aws_s3_bucket",
			Change: struct {
				Actions         []string        `json:"actions"`
				Before          map[string]any  `json:"before"`
				After           map[string]any  `json:"after"`
				BeforeSensitive map[string]any  `json:"before_sensitive"`
				AfterSensitive  map[string]any  `json:"after_sensitive"`
				AfterUnknown    map[string]any  `json:"after_unknown"`
				ReplacePaths    [][]interface{} `json:"replace_paths"`
			}{
				Actions: []string{"update"},
				Before:  map[string]any{"tags": map[string]any{"LastModifiedBy": "old"}},
				After:   map[string]any{"tags": map[string]any{"LastModifiedBy": "new"}},
			},
		},
	}}
	normalized := Normalize(plan, NormalizeOptions{IgnorePaths: []string{"tags.LastModifiedBy"}})
	if len(normalized.Resources[0].ChangedAttrs) != 0 {
		t.Fatalf("changed attrs = %#v, want empty", normalized.Resources[0].ChangedAttrs)
	}
}

func fixture(parts ...string) string {
	all := append([]string{"..", "..", "test", "fixtures"}, parts...)
	return filepath.Join(all...)
}
