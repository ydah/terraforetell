package candidates

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/ydah/terraforetell/internal/config"
	"github.com/ydah/terraforetell/internal/domain"
)

func TestDetectsProviderLockfileUpgrade(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, ".terraform.lock.hcl", lockfile("5.72.1"))
	git(t, root, "init")
	git(t, root, "add", ".")
	git(t, root, "-c", "user.email=test@example.com", "-c", "user.name=Test", "commit", "-m", "base")
	writeFile(t, root, ".terraform.lock.hcl", lockfile("6.0.0"))

	result := Detect(root, "HEAD", "WORKTREE", config.Default(), []domain.Workspace{{
		ID:           "root",
		Path:         ".",
		AbsolutePath: root,
		Criticality:  "medium",
	}})

	if len(result.Candidates) != 1 {
		t.Fatalf("candidate count = %d, want 1", len(result.Candidates))
	}
	candidate := result.Candidates[0]
	if candidate.Kind != "provider" || candidate.ToVersion != "6.0.0" || candidate.SemverJump != "major" {
		t.Fatalf("candidate = %#v", candidate)
	}
}

func TestDetectsLocalModuleContentChange(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "env/main.tf", `module "vpc" {
  source = "../modules/vpc"
}
`)
	writeFile(t, root, "modules/vpc/variables.tf", `variable "cidr_block" {
  type = string
}
`)
	git(t, root, "init")
	git(t, root, "add", ".")
	git(t, root, "-c", "user.email=test@example.com", "-c", "user.name=Test", "commit", "-m", "base")
	writeFile(t, root, "modules/vpc/variables.tf", `variable "cidr_block" {
  type = string
}

variable "az_count" {
  type = number
}
`)

	result := Detect(root, "HEAD", "WORKTREE", config.Default(), []domain.Workspace{{
		ID:           "env",
		Path:         "env",
		AbsolutePath: filepath.Join(root, "env"),
		Criticality:  "medium",
	}})

	if len(result.Candidates) != 1 {
		t.Fatalf("candidate count = %d, want 1", len(result.Candidates))
	}
	candidate := result.Candidates[0]
	if candidate.Kind != "module" || candidate.LocalPath != "modules/vpc" || candidate.ModuleCall != "module.vpc" {
		t.Fatalf("candidate = %#v", candidate)
	}
}

func lockfile(version string) string {
	return `provider "registry.terraform.io/hashicorp/aws" {
  version = "` + version + `"
}
`
}

func writeFile(t *testing.T, root, relative, contents string) {
	t.Helper()
	path := filepath.Join(root, relative)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func git(t *testing.T, root string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %s", args, output)
	}
}
