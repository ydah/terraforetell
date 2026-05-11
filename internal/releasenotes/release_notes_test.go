package releasenotes

import "testing"

func TestProviderRepoForSource(t *testing.T) {
	repo := ProviderRepoForSource("registry.terraform.io/hashicorp/aws")
	if repo != "hashicorp/terraform-provider-aws" {
		t.Fatalf("repo = %q", repo)
	}
}
