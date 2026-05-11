package policy

import (
	"github.com/ydah/terraforetell/internal/config"
	"github.com/ydah/terraforetell/internal/report"
)

func ShouldBlock(rep report.Report, cfg config.Config) bool {
	workspaces := map[string]string{}
	for _, workspace := range rep.Workspaces {
		workspaces[workspace.ID] = workspace.Criticality
	}
	for _, impact := range rep.Impacts {
		for _, rule := range cfg.Policy.FailOn {
			if rule.Severity != "" && string(impact.Severity) != rule.Severity {
				continue
			}
			if rule.WorkspaceCriticality != "" && workspaces[impact.WorkspaceID] != rule.WorkspaceCriticality {
				continue
			}
			return true
		}
	}
	return false
}
