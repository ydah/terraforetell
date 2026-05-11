package modulediff

import (
	"path/filepath"
	"testing"

	"github.com/ydah/terraforetell/internal/domain"
)

func TestDiffReportsRequiredVariableAndRemovedOutput(t *testing.T) {
	impacts, err := Diff(DiffOptions{
		OldRoot:              fixture("module", "base"),
		NewRoot:              fixture("module", "head"),
		ConsumerRoot:         fixture("module", "consumer"),
		ModuleCall:           "module.vpc",
		WorkspaceID:          "prod",
		WorkspaceCriticality: "critical",
	})
	if err != nil {
		t.Fatal(err)
	}
	assertImpact(t, impacts, "variable", "added_required")
	assertImpact(t, impacts, "variable", "default_removed")
	assertImpact(t, impacts, "output", "removed")
}

func TestDiffSupportsTerraformJSONModules(t *testing.T) {
	impacts, err := Diff(DiffOptions{
		OldRoot:              fixture("module_json", "base"),
		NewRoot:              fixture("module_json", "head"),
		WorkspaceID:          "prod",
		WorkspaceCriticality: "critical",
	})
	if err != nil {
		t.Fatal(err)
	}
	assertImpact(t, impacts, "variable", "added_required")
	assertImpact(t, impacts, "output", "removed")
}

func assertImpact(t *testing.T, impacts []domain.Impact, objectKind, changeType string) {
	t.Helper()
	for _, impact := range impacts {
		if impact.ObjectKind == objectKind && impact.ChangeType == changeType {
			return
		}
	}
	t.Fatalf("impact %s/%s not found in %#v", objectKind, changeType, impacts)
}

func fixture(parts ...string) string {
	all := append([]string{"..", "..", "test", "fixtures"}, parts...)
	return filepath.Join(all...)
}
