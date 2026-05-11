package policy

import (
	"testing"

	"github.com/ydah/terraforetell/internal/config"
	"github.com/ydah/terraforetell/internal/domain"
	"github.com/ydah/terraforetell/internal/report"
)

func TestShouldBlockBySeverityAndWorkspaceCriticality(t *testing.T) {
	cfg := config.Default()
	rep := report.New("", "", nil, []domain.Workspace{{
		ID:          "prod",
		Path:        ".",
		Criticality: "critical",
	}}, []domain.Impact{{
		WorkspaceID: "prod",
		Kind:        "plan_update",
		Severity:    domain.SeverityHigh,
		Confidence:  domain.ConfidenceHigh,
		Message:     "high impact",
	}}, nil)
	if !ShouldBlock(rep, cfg) {
		t.Fatal("expected report to block")
	}
}
