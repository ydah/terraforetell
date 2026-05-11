package config

import (
	"path/filepath"
	"testing"
)

func TestLoadWorkspacePolicyFromYAML(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "test", "fixtures", "config"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Workspaces) != 1 {
		t.Fatalf("workspace count = %d", len(cfg.Workspaces))
	}
	workspace := cfg.Workspaces[0]
	if workspace.ID != "prod-network" || workspace.Criticality != "critical" || workspace.Owners[0] != "team-platform" {
		t.Fatalf("workspace = %#v", workspace)
	}
	if len(cfg.Policy.FailOn) != 2 || cfg.Policy.FailOn[1].WorkspaceCriticality != "critical" {
		t.Fatalf("policy = %#v", cfg.Policy)
	}
	if cfg.Terraform.Binary != "terraform" || len(cfg.Terraform.DefaultArgs.Plan) == 0 {
		t.Fatalf("terraform defaults = %#v", cfg.Terraform)
	}
}
