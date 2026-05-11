package terraformrunner

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/ydah/terraforetell/internal/config"
	"github.com/ydah/terraforetell/internal/domain"
)

func TestRunTerraformAnalysisProducesArtifacts(t *testing.T) {
	if _, err := exec.LookPath("terraform"); err != nil {
		t.Skip("terraform is not installed")
	}
	root := t.TempDir()
	writeFile(t, root, "main.tf", `terraform {
  required_version = ">= 1.0.0"
}

output "example" {
  value = "ok"
}
`)
	git(t, root, "init")

	cfg := config.Default()
	cfg.Terraform.DefaultArgs.Init = []string{"-input=false", "-backend=false"}
	outDir := filepath.Join(root, ".terraforetell", "out")
	result := Run(Options{
		CWD:     root,
		Config:  cfg,
		BaseRef: "WORKTREE",
		HeadRef: "WORKTREE",
		Workspaces: []domain.Workspace{{
			ID:           "root",
			Path:         ".",
			AbsolutePath: root,
			Criticality:  "medium",
			Owners:       []string{},
			Env:          map[string]string{},
		}},
		OutDir: outDir,
	})
	if len(result.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %#v", result.Diagnostics)
	}
	artifacts := result.Artifacts["root"]
	if artifacts.Base.PlanJSONPath == "" || artifacts.Head.SchemaJSONPath == "" {
		t.Fatalf("artifacts = %#v", artifacts)
	}
	if _, err := os.Stat(artifacts.Base.PlanJSONPath); err != nil {
		t.Fatal(err)
	}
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
