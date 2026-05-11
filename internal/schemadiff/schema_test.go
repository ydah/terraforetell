package schemadiff

import (
	"path/filepath"
	"testing"

	"github.com/ydah/terraforetell/internal/hclrefs"
)

func TestDiffFilesReportsRemovedAttributeWithUsage(t *testing.T) {
	model, err := hclrefs.ParseRoot(fixture("schema", "root"))
	if err != nil {
		t.Fatal(err)
	}
	impacts, err := DiffFiles(
		fixture("schema", "old.json"),
		fixture("schema", "new.json"),
		model,
		"prod",
		"critical",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, impact := range impacts {
		if impact.ChangeType == "attribute_removed" && impact.ResourceType == "aws_s3_bucket" {
			found = true
			if len(impact.UsedBy) == 0 || impact.UsedBy[0].File != "main.tf" {
				t.Fatalf("missing used_by location: %#v", impact)
			}
		}
	}
	if !found {
		t.Fatalf("attribute_removed impact not found: %#v", impacts)
	}
}

func fixture(parts ...string) string {
	all := append([]string{"..", "..", "test", "fixtures"}, parts...)
	return filepath.Join(all...)
}
