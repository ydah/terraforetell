package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ydah/terraforetell/internal/candidates"
	"github.com/ydah/terraforetell/internal/codemod"
	"github.com/ydah/terraforetell/internal/config"
	"github.com/ydah/terraforetell/internal/domain"
	"github.com/ydah/terraforetell/internal/github"
	"github.com/ydah/terraforetell/internal/gitutil"
	"github.com/ydah/terraforetell/internal/hclrefs"
	"github.com/ydah/terraforetell/internal/modulediff"
	"github.com/ydah/terraforetell/internal/modulesource"
	"github.com/ydah/terraforetell/internal/plandiff"
	"github.com/ydah/terraforetell/internal/policy"
	"github.com/ydah/terraforetell/internal/releasenotes"
	"github.com/ydah/terraforetell/internal/report"
	"github.com/ydah/terraforetell/internal/sarif"
	"github.com/ydah/terraforetell/internal/schemadiff"
	"github.com/ydah/terraforetell/internal/terraformrunner"
	"github.com/ydah/terraforetell/internal/workspace"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Print(helpText())
		return 0
	}
	var err error
	switch args[0] {
	case "analyze":
		err = analyze(args[1:])
	case "schema-diff":
		err = schemaDiff(args[1:])
	case "module-diff":
		err = moduleDiff(args[1:])
	case "render-pr-comment":
		err = renderPRComment(args[1:])
	case "github-comment":
		err = githubComment(args[1:])
	case "release-notes":
		err = releaseNotes(args[1:])
	case "suggest-fixes":
		err = suggestFixes(args[1:])
	case "apply-patch":
		err = applyPatch(args[1:])
	default:
		err = exitError{code: 2, message: fmt.Sprintf("unknown command: %s\n\n%s", args[0], helpText())}
	}
	if err != nil {
		if status, ok := err.(exitError); ok {
			if status.message != "" {
				fmt.Fprintln(os.Stderr, status.message)
			}
			return status.code
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func analyze(args []string) error {
	flags := flag.NewFlagSet("analyze", flag.ContinueOnError)
	var selectedWorkspaces stringList
	baseRef := flags.String("base-ref", "WORKTREE", "base ref")
	headRef := flags.String("head-ref", "WORKTREE", "head ref")
	configPath := flags.String("config", "", "config file")
	outDir := flags.String("out-dir", ".terraforetell/out", "output directory")
	format := flags.String("format", "json,markdown", "output formats")
	planMode := flags.String("plan-mode", "hcl-only", "hcl-only, schema-only, or full")
	artifactDir := flags.String("artifact-dir", "", "artifact directory")
	basePlan := flags.String("base-plan-json", "", "baseline plan JSON")
	headPlan := flags.String("head-plan-json", "", "target plan JSON")
	oldSchema := flags.String("old-schema-json", "", "old provider schema JSON")
	newSchema := flags.String("new-schema-json", "", "new provider schema JSON")
	oldModuleRoot := flags.String("old-module-root", "", "old module root")
	newModuleRoot := flags.String("new-module-root", "", "new module root")
	consumerRoot := flags.String("consumer-root", "", "module consumer root")
	moduleCall := flags.String("module-call", "", "module call address")
	source := flags.String("source", "", "module source")
	fromVersion := flags.String("from", "", "from version")
	toVersion := flags.String("to", "", "to version")
	includeReleaseNotes := flags.Bool("include-release-notes", false, "include provider release notes")
	githubToken := flags.String("github-token", "", "GitHub token")
	maxUnknown := flags.Int("max-unknown-impacts", -1, "max unknown resources before reporting")
	flags.Var(&selectedWorkspaces, "workspace", "workspace id")
	if err := flags.Parse(args); err != nil {
		return err
	}

	cwd, _ := os.Getwd()
	cfg, err := config.Load(cwd, *configPath)
	if err != nil {
		return err
	}
	changedFiles := gitutil.DiffFiles(cwd, *baseRef, *headRef)
	workspaceInputs := changedFiles
	if len(workspaceInputs) == 0 {
		workspaceInputs = gitutil.ListTrackedTerraformFiles(cwd)
	}
	workspaces := workspace.Resolve(cwd, cfg, workspaceInputs, selectedWorkspaces)
	candidateResult := candidates.Detect(cwd, *baseRef, *headRef, cfg, workspaces)
	candidateIDs := candidateIDs(candidateResult.Candidates)
	unknownLimit := cfg.Policy.MaxUnknownImpacts
	if *maxUnknown >= 0 {
		unknownLimit = *maxUnknown
	}
	outPath := resolvePath(cwd, *outDir)

	var impacts []domain.Impact
	var limitations []string
	runnerArtifacts := map[string]terraformrunner.WorkspaceArtifacts{}
	if *planMode == "full" {
		runner := terraformrunner.Run(terraformrunner.Options{
			CWD:        cwd,
			Config:     cfg,
			BaseRef:    *baseRef,
			HeadRef:    *headRef,
			Workspaces: workspaces,
			OutDir:     outPath,
		})
		runnerArtifacts = runner.Artifacts
		limitations = append(limitations, runner.Diagnostics...)
	}
	for _, ws := range workspaces {
		model := safeParseHCLRoot(ws.AbsolutePath, &limitations)
		artifacts := artifactPaths(cwd, *artifactDir, ws, runnerArtifacts[ws.ID], *basePlan, *headPlan, *oldSchema, *newSchema)
		if artifacts.BasePlan != "" && artifacts.HeadPlan != "" && fileExists(artifacts.BasePlan) && fileExists(artifacts.HeadPlan) {
			base, err := plandiff.NormalizeFile(artifacts.BasePlan, plandiff.NormalizeOptions{
				WorkspaceID:       ws.ID,
				IgnorePaths:       ignoredTagPaths(ws),
				SensitivePatterns: sensitivePatterns(cfg),
			})
			if err != nil {
				return err
			}
			target, err := plandiff.NormalizeFile(artifacts.HeadPlan, plandiff.NormalizeOptions{
				WorkspaceID:       ws.ID,
				IgnorePaths:       ignoredTagPaths(ws),
				SensitivePatterns: sensitivePatterns(cfg),
			})
			if err != nil {
				return err
			}
			impacts = append(impacts, plandiff.Compare(base, target, ws.ID, ws.Criticality, candidateIDs)...)
			impacts = append(impacts, plandiff.UnknownImpacts(target, ws.ID, ws.Criticality, unknownLimit, candidateIDs)...)
		} else if *planMode != "hcl-only" {
			limitations = append(limitations, ws.ID+": plan diff skipped because base/head plan JSON artifacts were not available.")
		}
		if cfg.Analysis.SchemaDiff && artifacts.OldSchema != "" && artifacts.NewSchema != "" && fileExists(artifacts.OldSchema) && fileExists(artifacts.NewSchema) {
			schemaImpacts, err := schemadiff.DiffFiles(artifacts.OldSchema, artifacts.NewSchema, model, ws.ID, ws.Criticality, candidateIDs)
			if err != nil {
				return err
			}
			impacts = append(impacts, schemaImpacts...)
		} else if *planMode != "hcl-only" && cfg.Analysis.SchemaDiff {
			limitations = append(limitations, ws.ID+": provider schema diff skipped because old/new schema JSON artifacts were not available.")
		}
	}

	if *oldModuleRoot != "" && *newModuleRoot != "" {
		moduleImpacts, err := modulediff.Diff(modulediff.DiffOptions{
			OldRoot:              resolvePath(cwd, *oldModuleRoot),
			NewRoot:              resolvePath(cwd, *newModuleRoot),
			ConsumerRoot:         resolveOptionalPath(cwd, *consumerRoot, firstWorkspacePath(workspaces)),
			ModuleCall:           *moduleCall,
			Source:               *source,
			FromVersion:          *fromVersion,
			ToVersion:            *toVersion,
			WorkspaceID:          firstWorkspaceID(workspaces),
			WorkspaceCriticality: firstWorkspaceCriticality(workspaces),
			CandidateIDs:         candidateIDs,
		})
		if err != nil {
			return err
		}
		impacts = append(impacts, moduleImpacts...)
	} else if cfg.Analysis.ModuleAPIDiff {
		impacts = append(impacts, autoLocalModuleImpacts(cwd, *baseRef, *headRef, candidateResult.Candidates, workspaces)...)
	}
	if cfg.Analysis.ModuleAPIDiff && *oldModuleRoot == "" && *newModuleRoot == "" && moduleCandidateCount(candidateResult.Candidates) == 0 {
		limitations = append(limitations, "module API diff skipped unless --old-module-root and --new-module-root are provided.")
	}

	var releaseNotes []any
	if *includeReleaseNotes || cfg.Analysis.IncludeReleaseNotes {
		notes := releasenotes.Collect(candidateResult.Candidates, firstNonEmpty(*githubToken, os.Getenv("GITHUB_TOKEN")))
		releaseNotes = append(releaseNotes, notes.ReleaseNotes...)
		limitations = append(limitations, notes.Limitations...)
	}

	created := report.NewFull(*baseRef, *headRef, candidateResult.Candidates, workspaces, impacts, releaseNotes, dedupe(limitations))
	if err := os.MkdirAll(outPath, 0o755); err != nil {
		return err
	}
	if err := writeReports(created, outPath, splitCSV(*format)); err != nil {
		return err
	}
	fmt.Println(filepath.ToSlash(filepath.Join(*outDir, "report.json")))
	if policy.ShouldBlock(created, cfg) {
		return exitError{code: 1}
	}
	return nil
}

func schemaDiff(args []string) error {
	flags := flag.NewFlagSet("schema-diff", flag.ContinueOnError)
	oldPath := flags.String("old", "", "old provider schema JSON")
	newPath := flags.String("new", "", "new provider schema JSON")
	hclRoot := flags.String("hcl-root", ".", "HCL root")
	format := flags.String("format", "json", "json, markdown, or sarif")
	workspaceID := flags.String("workspace-id", "workspace", "workspace id")
	criticality := flags.String("workspace-criticality", "medium", "workspace criticality")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *oldPath == "" || *newPath == "" {
		return exitError{code: 2, message: "schema-diff requires --old and --new"}
	}
	model, err := hclrefs.ParseRoot(*hclRoot)
	if err != nil {
		return err
	}
	impacts, err := schemadiff.DiffFiles(*oldPath, *newPath, model, *workspaceID, *criticality, nil)
	if err != nil {
		return err
	}
	created := report.New(*oldPath, *newPath, nil, []domain.Workspace{{ID: *workspaceID, Path: *hclRoot, Criticality: *criticality}}, impacts, nil)
	if err := emit(created, *format); err != nil {
		return err
	}
	if created.Summary.Critical > 0 || created.Summary.High > 0 {
		return exitError{code: 1}
	}
	return nil
}

func moduleDiff(args []string) error {
	flags := flag.NewFlagSet("module-diff", flag.ContinueOnError)
	oldRoot := flags.String("old-root", "", "old module root")
	newRoot := flags.String("new-root", "", "new module root")
	fromRoot := flags.String("from-root", "", "old module root alias")
	toRoot := flags.String("to-root", "", "new module root alias")
	consumerRoot := flags.String("consumer-root", "", "consumer root")
	moduleCall := flags.String("module-call", "", "module call address")
	source := flags.String("source", "", "module source")
	oldSource := flags.String("old-source", "", "old module source")
	newSource := flags.String("new-source", "", "new module source")
	fromVersion := flags.String("from", "", "from version")
	toVersion := flags.String("to", "", "to version")
	cacheDir := flags.String("cache-dir", ".terraforetell/module-cache", "module cache directory")
	token := flags.String("token", "", "registry token")
	format := flags.String("format", "json", "json, markdown, or sarif")
	workspaceID := flags.String("workspace-id", "workspace", "workspace id")
	criticality := flags.String("workspace-criticality", "medium", "workspace criticality")
	if err := flags.Parse(args); err != nil {
		return err
	}
	cwd, _ := os.Getwd()
	resolvedOld := firstNonEmpty(*oldRoot, *fromRoot)
	resolvedNew := firstNonEmpty(*newRoot, *toRoot)
	if resolvedOld != "" {
		resolvedOld = resolvePath(cwd, resolvedOld)
	}
	if resolvedNew != "" {
		resolvedNew = resolvePath(cwd, resolvedNew)
	}
	if (resolvedOld == "" || resolvedNew == "") && (*source != "" || *oldSource != "" || *newSource != "") {
		pair, err := modulesource.ResolvePair(*source, *oldSource, *newSource, *fromVersion, *toVersion, cwd, resolvePath(cwd, *cacheDir), *token)
		if err != nil {
			return err
		}
		resolvedOld = pair.OldResolved.Root
		resolvedNew = pair.NewResolved.Root
	}
	if resolvedOld == "" || resolvedNew == "" {
		return exitError{code: 2, message: "module-diff requires --old-root/--new-root or --source with --from/--to"}
	}
	impacts, err := modulediff.Diff(modulediff.DiffOptions{
		OldRoot:              resolvedOld,
		NewRoot:              resolvedNew,
		ConsumerRoot:         resolveOptionalPath(cwd, *consumerRoot, ""),
		ModuleCall:           *moduleCall,
		Source:               *source,
		FromVersion:          *fromVersion,
		ToVersion:            *toVersion,
		WorkspaceID:          *workspaceID,
		WorkspaceCriticality: *criticality,
	})
	if err != nil {
		return err
	}
	created := report.New(*fromVersion, *toVersion, nil, []domain.Workspace{{ID: *workspaceID, Path: valueOr(*consumerRoot, "."), Criticality: *criticality}}, impacts, nil)
	if err := emit(created, *format); err != nil {
		return err
	}
	if created.Summary.Critical > 0 || created.Summary.High > 0 {
		return exitError{code: 1}
	}
	return nil
}

func renderPRComment(args []string) error {
	flags := flag.NewFlagSet("render-pr-comment", flag.ContinueOnError)
	reportPath := flags.String("report", "", "report JSON")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *reportPath == "" {
		return exitError{code: 2, message: "render-pr-comment requires --report"}
	}
	parsed, err := readReport(*reportPath)
	if err != nil {
		return err
	}
	fmt.Print(report.Markdown(parsed))
	return nil
}

func githubComment(args []string) error {
	flags := flag.NewFlagSet("github-comment", flag.ContinueOnError)
	reportPath := flags.String("report", "", "report JSON")
	repo := flags.String("repo", "", "owner/repo")
	pr := flags.String("pr", "", "pull request number")
	prNumber := flags.String("pr-number", "", "pull request number")
	token := flags.String("token", "", "GitHub token")
	marker := flags.String("marker", github.DefaultCommentMarker, "comment marker")
	dryRun := flags.Bool("dry-run", false, "print comment body")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *reportPath == "" {
		return exitError{code: 2, message: "github-comment requires --report"}
	}
	parsed, err := readReport(*reportPath)
	if err != nil {
		return err
	}
	context := github.ContextFromEnv()
	result, err := github.UpsertPullRequestComment(github.UpsertOptions{
		Report:   parsed,
		Repo:     firstNonEmpty(*repo, context.Repo),
		PRNumber: firstNonEmpty(*pr, *prNumber, context.PRNumber),
		Token:    firstNonEmpty(*token, context.Token),
		Marker:   *marker,
		DryRun:   *dryRun,
	})
	if err != nil {
		return err
	}
	if *dryRun {
		fmt.Print(result.Body)
		return nil
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(map[string]any{"action": result.Action, "id": result.ID})
}

func releaseNotes(args []string) error {
	flags := flag.NewFlagSet("release-notes", flag.ContinueOnError)
	provider := flags.String("provider", "", "provider source")
	source := flags.String("source", "", "provider source")
	repo := flags.String("repo", "", "GitHub repo")
	fromVersion := flags.String("from", "", "from version")
	toVersion := flags.String("to", "", "to version")
	token := flags.String("token", "", "GitHub token")
	format := flags.String("format", "json", "json or markdown")
	if err := flags.Parse(args); err != nil {
		return err
	}
	providerSource := firstNonEmpty(*provider, *source)
	if providerSource == "" {
		return exitError{code: 2, message: "release-notes requires --provider or --source"}
	}
	notes, err := releasenotes.FetchProviderReleaseNotes(providerSource, *repo, *fromVersion, *toVersion, firstNonEmpty(*token, os.Getenv("GITHUB_TOKEN")))
	if err != nil {
		return err
	}
	if *format == "markdown" || *format == "md" {
		fmt.Print(releasenotes.Markdown(notes))
		return nil
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(notes)
}

func suggestFixes(args []string) error {
	flags := flag.NewFlagSet("suggest-fixes", flag.ContinueOnError)
	var rulepacks stringList
	reportPath := flags.String("report", "", "report JSON")
	hclRoot := flags.String("hcl-root", ".", "HCL root")
	out := flags.String("out", "", "patch output")
	flags.Var(&rulepacks, "rulepack", "rulepack YAML")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *reportPath == "" {
		return exitError{code: 2, message: "suggest-fixes requires --report"}
	}
	parsed, err := readReport(*reportPath)
	if err != nil {
		return err
	}
	cwd, _ := os.Getwd()
	patches, err := codemod.Suggest(parsed, absPaths(cwd, rulepacks), resolvePath(cwd, *hclRoot))
	if err != nil {
		return err
	}
	if *out != "" {
		if err := codemod.WritePatchFile(resolvePath(cwd, *out), patches); err != nil {
			return err
		}
	} else {
		fmt.Print(codemod.RenderUnifiedDiff(patches))
	}
	if len(patches) > 0 {
		return exitError{code: 1}
	}
	return nil
}

func applyPatch(args []string) error {
	flags := flag.NewFlagSet("apply-patch", flag.ContinueOnError)
	patchFile := flags.String("patch", "", "patch file")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *patchFile == "" && flags.NArg() > 0 {
		*patchFile = flags.Arg(0)
	}
	if *patchFile == "" {
		return exitError{code: 2, message: "apply-patch requires a patch file"}
	}
	cmd := exec.Command("git", "apply", *patchFile)
	cmd.Stderr = os.Stderr
	cmd.Stdout = os.Stdout
	if err := cmd.Run(); err != nil {
		return exitError{code: 4}
	}
	return nil
}

func writeReports(created report.Report, outDir string, formats []string) error {
	for _, format := range formats {
		switch format {
		case "json":
			file, err := os.Create(filepath.Join(outDir, "report.json"))
			if err != nil {
				return err
			}
			if err := report.WriteJSON(file, created); err != nil {
				_ = file.Close()
				return err
			}
			_ = file.Close()
		case "markdown", "md":
			if err := os.WriteFile(filepath.Join(outDir, "report.md"), []byte(report.Markdown(created)), 0o644); err != nil {
				return err
			}
		case "sarif":
			file, err := os.Create(filepath.Join(outDir, "report.sarif"))
			if err != nil {
				return err
			}
			encoder := json.NewEncoder(file)
			encoder.SetIndent("", "  ")
			if err := encoder.Encode(sarif.Render(created)); err != nil {
				_ = file.Close()
				return err
			}
			_ = file.Close()
		}
	}
	return nil
}

func emit(created report.Report, format string) error {
	if format == "markdown" || format == "md" {
		fmt.Print(report.Markdown(created))
		return nil
	}
	if format == "sarif" {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(sarif.Render(created))
	}
	return report.WriteJSON(os.Stdout, created)
}

type artifactSet struct {
	BasePlan  string
	HeadPlan  string
	OldSchema string
	NewSchema string
}

func artifactPaths(cwd, artifactDir string, ws domain.Workspace, runner terraformrunner.WorkspaceArtifacts, basePlan, headPlan, oldSchema, newSchema string) artifactSet {
	result := artifactSet{
		BasePlan:  runner.Base.PlanJSONPath,
		HeadPlan:  runner.Head.PlanJSONPath,
		OldSchema: runner.Base.SchemaJSONPath,
		NewSchema: runner.Head.SchemaJSONPath,
	}
	if artifactDir != "" {
		artifactRoot := resolvePath(cwd, artifactDir)
		result.BasePlan = filepath.Join(artifactRoot, "base", ws.ID, "tfplan.json")
		result.HeadPlan = filepath.Join(artifactRoot, "head", ws.ID, "tfplan.json")
		result.OldSchema = filepath.Join(artifactRoot, "base", ws.ID, "providers.schema.json")
		result.NewSchema = filepath.Join(artifactRoot, "head", ws.ID, "providers.schema.json")
	}
	if basePlan != "" {
		result.BasePlan = absOrEmpty(basePlan)
	}
	if headPlan != "" {
		result.HeadPlan = absOrEmpty(headPlan)
	}
	if oldSchema != "" {
		result.OldSchema = absOrEmpty(oldSchema)
	}
	if newSchema != "" {
		result.NewSchema = absOrEmpty(newSchema)
	}
	return result
}

func safeParseHCLRoot(root string, limitations *[]string) hclrefs.Model {
	model, err := hclrefs.ParseRoot(root)
	if err != nil {
		*limitations = append(*limitations, root+": HCL reference analysis failed: "+err.Error())
		return hclrefs.Model{}
	}
	return model
}

func autoLocalModuleImpacts(cwd, baseRef, headRef string, detected []domain.Candidate, workspaces []domain.Workspace) []domain.Impact {
	var impacts []domain.Impact
	tempRoot, err := os.MkdirTemp("", "terraforetell-module-diff-")
	if err != nil {
		return impacts
	}
	workspacesByID := map[string]domain.Workspace{}
	for _, ws := range workspaces {
		workspacesByID[ws.ID] = ws
	}
	for _, candidate := range detected {
		if candidate.Kind != "module" || candidate.LocalPath == "" {
			continue
		}
		oldRoot, err := gitutil.MaterializePathAtRef(cwd, baseRef, candidate.LocalPath, filepath.Join(tempRoot, candidate.ID, "base"))
		if err != nil {
			continue
		}
		newRoot, err := gitutil.MaterializePathAtRef(cwd, headRef, candidate.LocalPath, filepath.Join(tempRoot, candidate.ID, "head"))
		if err != nil {
			continue
		}
		ws := workspacesByID[candidate.Workspace]
		if ws.ID == "" && len(workspaces) > 0 {
			ws = workspaces[0]
		}
		diff, err := modulediff.Diff(modulediff.DiffOptions{
			OldRoot:              oldRoot,
			NewRoot:              newRoot,
			ConsumerRoot:         ws.AbsolutePath,
			Source:               candidate.Source,
			FromVersion:          candidate.FromVersion,
			ToVersion:            candidate.ToVersion,
			ModuleCall:           candidate.ModuleCall,
			WorkspaceID:          ws.ID,
			WorkspaceCriticality: ws.Criticality,
			CandidateIDs:         []string{candidate.ID},
		})
		if err == nil {
			impacts = append(impacts, diff...)
		}
	}
	return impacts
}

func readReport(path string) (report.Report, error) {
	bytes, err := os.ReadFile(path)
	if err != nil {
		return report.Report{}, err
	}
	var parsed report.Report
	return parsed, json.Unmarshal(bytes, &parsed)
}

func splitCSV(value string) []string {
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			result = append(result, part)
		}
	}
	return result
}

func ignoredTagPaths(ws domain.Workspace) []string {
	var paths []string
	for _, key := range ws.AllowedUpdateNoise.TagKeys {
		paths = append(paths, "tags."+key, "tags_all."+key)
	}
	return paths
}

func sensitivePatterns(cfg config.Config) []string {
	if !cfg.Redaction.Enabled {
		return nil
	}
	return cfg.Redaction.AdditionalSensitivePatterns
}

func candidateIDs(candidates []domain.Candidate) []string {
	result := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		result = append(result, candidate.ID)
	}
	return result
}

func moduleCandidateCount(candidates []domain.Candidate) int {
	count := 0
	for _, candidate := range candidates {
		if candidate.Kind == "module" {
			count++
		}
	}
	return count
}

func firstWorkspaceID(workspaces []domain.Workspace) string {
	if len(workspaces) == 0 {
		return "workspace"
	}
	return workspaces[0].ID
}

func firstWorkspacePath(workspaces []domain.Workspace) string {
	if len(workspaces) == 0 {
		return ""
	}
	return workspaces[0].AbsolutePath
}

func firstWorkspaceCriticality(workspaces []domain.Workspace) string {
	if len(workspaces) == 0 {
		return "medium"
	}
	return workspaces[0].Criticality
}

func resolveOptionalPath(cwd, value, fallback string) string {
	if value == "" {
		return fallback
	}
	return resolvePath(cwd, value)
}

func resolvePath(cwd, value string) string {
	if filepath.IsAbs(value) {
		return value
	}
	return filepath.Join(cwd, value)
}

func absOrEmpty(value string) string {
	if value == "" || filepath.IsAbs(value) {
		return value
	}
	cwd, _ := os.Getwd()
	return filepath.Join(cwd, value)
}

func absPaths(cwd string, values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if filepath.IsAbs(value) {
			result = append(result, value)
		} else {
			result = append(result, filepath.Join(cwd, value))
		}
	}
	return result
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func valueOr(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func dedupe(items []string) []string {
	seen := map[string]bool{}
	var result []string
	for _, item := range items {
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		result = append(result, item)
	}
	return result
}

type stringList []string

func (list *stringList) String() string {
	return strings.Join(*list, ",")
}

func (list *stringList) Set(value string) error {
	for _, part := range splitCSV(value) {
		*list = append(*list, part)
	}
	return nil
}

type exitError struct {
	code    int
	message string
}

func (err exitError) Error() string {
	return err.message
}

func helpText() string {
	return `TerraForetell

Usage:
  terraforetell analyze [--base-ref REF --head-ref REF] [--config FILE] [--out-dir DIR]
  terraforetell schema-diff --old old.providers.schema.json --new new.providers.schema.json [--hcl-root DIR]
  terraforetell module-diff --old-root DIR --new-root DIR [--consumer-root DIR]
  terraforetell module-diff --source app.terraform.io/acme/vpc/aws --from 2.9.0 --to 3.0.0
  terraforetell render-pr-comment --report report.json
  terraforetell github-comment --report report.json --repo owner/repo --pr 123
  terraforetell release-notes --provider registry.terraform.io/hashicorp/aws --from 5.72.1 --to 6.0.0
  terraforetell suggest-fixes --report report.json --rulepack rules.yaml [--hcl-root DIR --out patch.diff]
  terraforetell apply-patch patch.diff

Analyze options:
  --plan-mode hcl-only|schema-only|full   Default: hcl-only. full runs Terraform in git worktrees.
  --base-plan-json FILE --head-plan-json FILE
  --old-schema-json FILE --new-schema-json FILE
  --artifact-dir DIR                     Looks for base/<workspace>/tfplan.json and providers.schema.json.
  --format json,markdown,sarif
`
}
