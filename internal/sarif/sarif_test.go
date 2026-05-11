package sarif

import (
	"testing"

	"github.com/ydah/terraforetell/internal/domain"
	"github.com/ydah/terraforetell/internal/report"
)

func TestRenderSARIFUsesImpactLocations(t *testing.T) {
	rep := report.New("", "", nil, nil, []domain.Impact{{
		Kind:       "provider_schema",
		ChangeType: "attribute_removed",
		Severity:   domain.SeverityHigh,
		Message:    "removed",
		UsedBy:     []domain.SourceLocation{{File: "main.tf", Line: 3}},
	}}, nil)
	rendered := Render(rep)
	if len(rendered.Runs) != 1 || len(rendered.Runs[0].Results) != 1 {
		t.Fatalf("rendered = %#v", rendered)
	}
	result := rendered.Runs[0].Results[0]
	if result.Level != "error" || result.Locations[0].PhysicalLocation.ArtifactLocation.URI != "main.tf" {
		t.Fatalf("result = %#v", result)
	}
}
