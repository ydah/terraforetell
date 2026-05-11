package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSchemaDiffCommandEmitsReport(t *testing.T) {
	code, stdout, stderr := captureRun(t, []string{
		"schema-diff",
		"--old", "../../test/fixtures/schema/old.json",
		"--new", "../../test/fixtures/schema/new.json",
		"--hcl-root", "../../test/fixtures/schema/root",
		"--format", "json",
	})
	if code != 1 {
		t.Fatalf("code = %d, stderr = %s", code, stderr)
	}
	if !strings.Contains(stdout, `"kind": "provider_schema"`) {
		t.Fatalf("stdout = %s", stdout)
	}
}

func TestGitHubCommentDryRunCommand(t *testing.T) {
	reportPath := filepath.Join(t.TempDir(), "report.json")
	if err := os.WriteFile(reportPath, []byte(`{
  "schema_version": "1.0",
  "generated_at": "2026-01-01T00:00:00Z",
  "summary": {"workspaces_analyzed": 1, "candidates": 0, "blocking_impacts": 0, "critical": 0, "high": 0, "medium": 0, "low": 0, "info": 0},
  "candidates": [],
  "workspaces": [{"id": "root", "path": ".", "criticality": "medium", "owners": [], "inferred": true}],
  "impacts": [],
  "suggested_patches": [],
  "release_notes": [],
  "limitations": []
}`), 0o644); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := captureRun(t, []string{
		"github-comment",
		"--report", reportPath,
		"--repo", "owner/repo",
		"--pr", "123",
		"--dry-run",
	})
	if code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, stderr)
	}
	if !strings.Contains(stdout, "<!-- terraforetell-report -->") || !strings.Contains(stdout, "TerraForetell Upgrade Impact Report") {
		t.Fatalf("stdout = %s", stdout)
	}
}

func TestSuggestFixesCommand(t *testing.T) {
	reportPath := filepath.Join(t.TempDir(), "report.json")
	if err := os.WriteFile(reportPath, []byte(`{
  "schema_version": "1.0",
  "generated_at": "2026-01-01T00:00:00Z",
  "summary": {"workspaces_analyzed": 1, "candidates": 0, "blocking_impacts": 1, "critical": 0, "high": 1, "medium": 0, "low": 0, "info": 0},
  "candidates": [],
  "workspaces": [],
  "impacts": [{
    "workspace_id": "root",
    "kind": "provider_schema",
    "provider": "registry.terraform.io/hashicorp/aws",
    "resource_type": "aws_s3_bucket",
    "severity": "high",
    "confidence": "high",
    "change_type": "attribute_removed",
    "attribute_path": ["acl"],
    "used_by": [{"file": "main.tf", "line": 3, "address": "aws_s3_bucket.logs"}],
    "message": "removed"
  }],
  "suggested_patches": [],
  "release_notes": [],
  "limitations": []
}`), 0o644); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := captureRun(t, []string{
		"suggest-fixes",
		"--report", reportPath,
		"--rulepack", "../../rulepacks/aws.yaml",
		"--hcl-root", "../../test/fixtures/codemod",
	})
	if code != 1 {
		t.Fatalf("code = %d, stderr = %s", code, stderr)
	}
	if !strings.Contains(stdout, "access_control") {
		t.Fatalf("stdout = %s", stdout)
	}
}

func captureRun(t *testing.T, args []string) (int, string, string) {
	t.Helper()
	originalStdout := os.Stdout
	originalStderr := os.Stderr
	stdoutReader, stdoutWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stderrReader, stderrWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = stdoutWriter
	os.Stderr = stderrWriter
	t.Cleanup(func() {
		os.Stdout = originalStdout
		os.Stderr = originalStderr
	})

	code := run(args)
	_ = stdoutWriter.Close()
	_ = stderrWriter.Close()
	var stdout, stderr bytes.Buffer
	_, _ = io.Copy(&stdout, stdoutReader)
	_, _ = io.Copy(&stderr, stderrReader)
	return code, stdout.String(), stderr.String()
}
