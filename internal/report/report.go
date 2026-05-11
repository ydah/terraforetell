package report

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/ydah/terraforetell/internal/domain"
)

type Summary struct {
	WorkspacesAnalyzed int `json:"workspaces_analyzed"`
	Candidates         int `json:"candidates"`
	BlockingImpacts    int `json:"blocking_impacts"`
	Critical           int `json:"critical"`
	High               int `json:"high"`
	Medium             int `json:"medium"`
	Low                int `json:"low"`
	Info               int `json:"info"`
}

type Report struct {
	SchemaVersion    string             `json:"schema_version"`
	GeneratedAt      string             `json:"generated_at"`
	BaseRef          string             `json:"base_ref,omitempty"`
	HeadRef          string             `json:"head_ref,omitempty"`
	Summary          Summary            `json:"summary"`
	Candidates       []domain.Candidate `json:"candidates"`
	Workspaces       []domain.Workspace `json:"workspaces"`
	Impacts          []domain.Impact    `json:"impacts"`
	SuggestedPatches []any              `json:"suggested_patches"`
	ReleaseNotes     []any              `json:"release_notes"`
	Limitations      []string           `json:"limitations"`
}

func New(baseRef, headRef string, candidates []domain.Candidate, workspaces []domain.Workspace, impacts []domain.Impact, limitations []string) Report {
	return NewFull(baseRef, headRef, candidates, workspaces, impacts, nil, limitations)
}

func NewFull(baseRef, headRef string, candidates []domain.Candidate, workspaces []domain.Workspace, impacts []domain.Impact, releaseNotes []any, limitations []string) Report {
	if candidates == nil {
		candidates = []domain.Candidate{}
	}
	if workspaces == nil {
		workspaces = []domain.Workspace{}
	}
	if impacts == nil {
		impacts = []domain.Impact{}
	}
	if limitations == nil {
		limitations = []string{}
	}
	if releaseNotes == nil {
		releaseNotes = []any{}
	}
	for index := range workspaces {
		if workspaces[index].Owners == nil {
			workspaces[index].Owners = []string{}
		}
	}
	for i := range impacts {
		if impacts[i].ID == "" {
			impacts[i].ID = fmt.Sprintf("impact-%03d", i+1)
		}
	}
	return Report{
		SchemaVersion:    "1.0",
		GeneratedAt:      time.Now().UTC().Format(time.RFC3339),
		BaseRef:          baseRef,
		HeadRef:          headRef,
		Summary:          summarize(candidates, workspaces, impacts),
		Candidates:       candidates,
		Workspaces:       workspaces,
		Impacts:          impacts,
		SuggestedPatches: []any{},
		ReleaseNotes:     releaseNotes,
		Limitations:      limitations,
	}
}

func WriteJSON(writer io.Writer, report Report) error {
	encoder := json.NewEncoder(writer)
	encoder.SetIndent("", "  ")
	return encoder.Encode(report)
}

func Markdown(report Report) string {
	var builder strings.Builder
	blocked := report.Summary.Critical > 0 || report.Summary.High > 0
	builder.WriteString("## TerraForetell Upgrade Impact Report\n\n")
	if blocked {
		builder.WriteString("結論: **BLOCKED**\n\n")
	} else {
		builder.WriteString("結論: **PASS**\n\n")
	}
	builder.WriteString(fmt.Sprintf("- 対象 upgrade: %s\n", formatCandidates(report.Candidates)))
	builder.WriteString(fmt.Sprintf("- 解析 workspace: %d\n", report.Summary.WorkspacesAnalyzed))
	builder.WriteString(fmt.Sprintf("- blocking impact: %d critical, %d high\n\n", report.Summary.Critical, report.Summary.High))

	for _, severity := range []domain.Severity{domain.SeverityCritical, domain.SeverityHigh, domain.SeverityMedium, domain.SeverityLow, domain.SeverityInfo} {
		impacts := filterImpacts(report.Impacts, severity)
		if len(impacts) == 0 {
			continue
		}
		builder.WriteString(fmt.Sprintf("### %s\n\n", strings.Title(string(severity))))
		builder.WriteString("| workspace | target | impact | reason |\n|---|---|---|---|\n")
		for _, impact := range impacts {
			builder.WriteString(fmt.Sprintf("| %s | `%s` | %s | %s |\n", impact.WorkspaceID, targetLabel(impact), impact.Kind, escape(impact.Message)))
		}
		builder.WriteString("\n")
	}

	if len(report.Limitations) > 0 {
		builder.WriteString("### Limitations\n\n")
		for _, limitation := range report.Limitations {
			builder.WriteString("- " + limitation + "\n")
		}
		builder.WriteString("\n")
	}
	return builder.String()
}

func summarize(candidates []domain.Candidate, workspaces []domain.Workspace, impacts []domain.Impact) Summary {
	summary := Summary{WorkspacesAnalyzed: len(workspaces), Candidates: len(candidates)}
	for _, impact := range impacts {
		switch impact.Severity {
		case domain.SeverityCritical:
			summary.Critical++
			summary.BlockingImpacts++
		case domain.SeverityHigh:
			summary.High++
			summary.BlockingImpacts++
		case domain.SeverityMedium:
			summary.Medium++
		case domain.SeverityLow:
			summary.Low++
		default:
			summary.Info++
		}
	}
	return summary
}

func filterImpacts(impacts []domain.Impact, severity domain.Severity) []domain.Impact {
	var filtered []domain.Impact
	for _, impact := range impacts {
		if impact.Severity == severity {
			filtered = append(filtered, impact)
		}
	}
	sort.Slice(filtered, func(i, j int) bool { return filtered[i].WorkspaceID < filtered[j].WorkspaceID })
	return filtered
}

func formatCandidates(candidates []domain.Candidate) string {
	if len(candidates) == 0 {
		return "検出なし"
	}
	parts := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		version := ""
		if candidate.FromVersion != "" || candidate.ToVersion != "" {
			version = fmt.Sprintf(" %s -> %s", valueOrQuestion(candidate.FromVersion), valueOrQuestion(candidate.ToVersion))
		}
		parts = append(parts, fmt.Sprintf("`%s%s`", candidate.Source, version))
	}
	return strings.Join(parts, ", ")
}

func valueOrQuestion(value string) string {
	if value == "" {
		return "?"
	}
	return value
}

func targetLabel(impact domain.Impact) string {
	for _, value := range []string{impact.ResourceAddress, impact.ResourceType, impact.DataSourceType, impact.ModuleSource, impact.Name, impact.Provider, impact.Kind} {
		if value != "" {
			return value
		}
	}
	return "-"
}

func escape(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(value, "|", "\\|"), "\n", " ")
}
