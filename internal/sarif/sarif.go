package sarif

import (
	"strings"

	"github.com/ydah/terraforetell/internal/domain"
	"github.com/ydah/terraforetell/internal/report"
)

type Log struct {
	Version string `json:"version"`
	Schema  string `json:"$schema"`
	Runs    []Run  `json:"runs"`
}

type Run struct {
	Tool    Tool     `json:"tool"`
	Results []Result `json:"results"`
}

type Tool struct {
	Driver Driver `json:"driver"`
}

type Driver struct {
	Name           string `json:"name"`
	InformationURI string `json:"informationUri"`
	Rules          []Rule `json:"rules"`
}

type Rule struct {
	ID                   string        `json:"id"`
	ShortDescription     Text          `json:"shortDescription"`
	FullDescription      Text          `json:"fullDescription"`
	DefaultConfiguration Configuration `json:"defaultConfiguration"`
}

type Result struct {
	RuleID    string     `json:"ruleId"`
	Level     string     `json:"level"`
	Message   Text       `json:"message"`
	Locations []Location `json:"locations"`
}

type Text struct {
	Text string `json:"text"`
}

type Configuration struct {
	Level string `json:"level"`
}

type Location struct {
	PhysicalLocation PhysicalLocation `json:"physicalLocation"`
}

type PhysicalLocation struct {
	ArtifactLocation ArtifactLocation `json:"artifactLocation"`
	Region           Region           `json:"region"`
}

type ArtifactLocation struct {
	URI string `json:"uri"`
}

type Region struct {
	StartLine int `json:"startLine"`
}

func Render(rep report.Report) Log {
	ruleMap := map[string]Rule{}
	var results []Result
	for _, impact := range rep.Impacts {
		locations := sourceLocations(impact)
		if len(locations) == 0 {
			continue
		}
		ruleID := strings.Trim(strings.Join([]string{impact.Kind, impact.ChangeType}, "."), ".")
		level := level(impact.Severity)
		ruleMap[ruleID] = Rule{
			ID:                   ruleID,
			ShortDescription:     Text{Text: ruleID},
			FullDescription:      Text{Text: firstNonEmpty(impact.Message, ruleID)},
			DefaultConfiguration: Configuration{Level: level},
		}
		for _, source := range locations {
			line := source.Line
			if line < 1 {
				line = 1
			}
			results = append(results, Result{
				RuleID:  ruleID,
				Level:   level,
				Message: Text{Text: firstNonEmpty(impact.Message, impact.Kind)},
				Locations: []Location{{
					PhysicalLocation: PhysicalLocation{
						ArtifactLocation: ArtifactLocation{URI: source.File},
						Region:           Region{StartLine: line},
					},
				}},
			})
		}
	}
	rules := make([]Rule, 0, len(ruleMap))
	for _, rule := range ruleMap {
		rules = append(rules, rule)
	}
	return Log{
		Version: "2.1.0",
		Schema:  "https://json.schemastore.org/sarif-2.1.0.json",
		Runs: []Run{{
			Tool: Tool{Driver: Driver{
				Name:           "TerraForetell",
				InformationURI: "https://github.com/ydah/terraforetell",
				Rules:          rules,
			}},
			Results: results,
		}},
	}
}

func sourceLocations(impact domain.Impact) []domain.SourceLocation {
	if len(impact.UsedBy) > 0 {
		return impact.UsedBy
	}
	if len(impact.ConsumerReferences) > 0 {
		return impact.ConsumerReferences
	}
	return nil
}

func level(severity domain.Severity) string {
	if severity == domain.SeverityCritical || severity == domain.SeverityHigh {
		return "error"
	}
	if severity == domain.SeverityMedium {
		return "warning"
	}
	return "note"
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
