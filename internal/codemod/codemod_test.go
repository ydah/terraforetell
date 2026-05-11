package codemod

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ydah/terraforetell/internal/domain"
	"github.com/ydah/terraforetell/internal/report"
)

func TestSuggestsScopedHCLRename(t *testing.T) {
	rep := report.New("", "", nil, nil, []domain.Impact{{
		Kind:          "provider_schema",
		Provider:      "registry.terraform.io/hashicorp/aws",
		ResourceType:  "aws_s3_bucket",
		ChangeType:    "attribute_removed",
		AttributePath: []string{"acl"},
		UsedBy:        []domain.SourceLocation{{File: "main.tf", Address: "aws_s3_bucket.logs"}},
	}}, nil)

	patches, err := Suggest(rep, []string{filepath.Join("..", "..", "rulepacks", "aws.yaml")}, filepath.Join("..", "..", "test", "fixtures", "codemod"))
	if err != nil {
		t.Fatal(err)
	}
	diff := RenderUnifiedDiff(patches)
	if !strings.Contains(diff, `-  acl    = "private"`) || !strings.Contains(diff, `+  access_control    = "private"`) {
		t.Fatalf("diff =\n%s", diff)
	}
	if strings.Contains(diff, "public-read") {
		t.Fatalf("diff should be scoped to logs resource:\n%s", diff)
	}
}

func TestSuggestsTerraformJSONRename(t *testing.T) {
	rep := report.New("", "", nil, nil, []domain.Impact{{
		Kind:          "provider_schema",
		Provider:      "registry.terraform.io/hashicorp/aws",
		ResourceType:  "aws_s3_bucket",
		ChangeType:    "attribute_removed",
		AttributePath: []string{"acl"},
		UsedBy:        []domain.SourceLocation{{File: "main.tf.json", Address: "aws_s3_bucket.logs"}},
	}}, nil)

	patches, err := Suggest(rep, []string{filepath.Join("..", "..", "rulepacks", "aws.yaml")}, filepath.Join("..", "..", "test", "fixtures", "codemod"))
	if err != nil {
		t.Fatal(err)
	}
	diff := RenderUnifiedDiff(patches)
	if !strings.Contains(diff, `+        "access_control": "private"`) || strings.Contains(diff, `+        "acl": "private"`) {
		t.Fatalf("diff =\n%s", diff)
	}
}
