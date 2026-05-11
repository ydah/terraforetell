package hclrefs

import (
	"path/filepath"
	"testing"
)

func TestParseRootParsesNativeHCL(t *testing.T) {
	model, err := ParseRoot(fixture("schema", "root"))
	if err != nil {
		t.Fatal(err)
	}
	if len(model.Resources) != 1 {
		t.Fatalf("resources = %d, want 1", len(model.Resources))
	}
	if model.Resources[0].Type != "aws_s3_bucket" {
		t.Fatalf("resource type = %s", model.Resources[0].Type)
	}
	if !contains(model.Resources[0].Attributes, "acl") {
		t.Fatalf("expected acl attribute in %#v", model.Resources[0].Attributes)
	}
}

func TestParseRootParsesTerraformJSONAPI(t *testing.T) {
	model, err := ParseRoot(fixture("tfjson"))
	if err != nil {
		t.Fatal(err)
	}
	if model.RequiredVersion != ">= 1.6.0" {
		t.Fatalf("required version = %q", model.RequiredVersion)
	}
	if model.RequiredProviders["aws"].Source != "registry.terraform.io/hashicorp/aws" {
		t.Fatalf("provider source = %q", model.RequiredProviders["aws"].Source)
	}
	if !model.Variables["az_count"].Required {
		t.Fatalf("az_count should be required")
	}
	if !model.Outputs["subnet_ids"].Sensitive {
		t.Fatalf("subnet_ids should be sensitive")
	}
}

func fixture(parts ...string) string {
	all := append([]string{"..", "..", "test", "fixtures"}, parts...)
	return filepath.Join(all...)
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
