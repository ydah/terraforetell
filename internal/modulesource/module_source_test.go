package modulesource

import "testing"

func TestParseGitSourceRefAndSubdir(t *testing.T) {
	parsed := Parse("git::https://github.com/acme/vpc.git//modules/main?ref=v1.2.3")
	if parsed.Raw != "https://github.com/acme/vpc.git" {
		t.Fatalf("raw = %q", parsed.Raw)
	}
	if parsed.Subdir != "modules/main" {
		t.Fatalf("subdir = %q", parsed.Subdir)
	}
	if parsed.Ref != "v1.2.3" {
		t.Fatalf("ref = %q", parsed.Ref)
	}
}

func TestParseRegistrySource(t *testing.T) {
	parsed, err := ParseRegistry("app.terraform.io/acme/vpc/aws")
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Host != "app.terraform.io" || parsed.Namespace != "acme" || parsed.Name != "vpc" || parsed.Provider != "aws" {
		t.Fatalf("parsed = %#v", parsed)
	}
}
