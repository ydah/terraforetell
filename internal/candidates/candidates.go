package candidates

import (
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/ydah/terraforetell/internal/config"
	"github.com/ydah/terraforetell/internal/domain"
	"github.com/ydah/terraforetell/internal/gitutil"
	"github.com/ydah/terraforetell/internal/hclrefs"
	"github.com/ydah/terraforetell/internal/semver"
	"github.com/ydah/terraforetell/internal/workspace"
)

type Result struct {
	ChangedFiles []string
	Candidates   []domain.Candidate
}

type builder struct {
	domain.Candidate
	affected map[string]bool
}

func Detect(cwd, baseRef, headRef string, cfg config.Config, workspaces []domain.Workspace) Result {
	changedFiles := gitutil.DiffFiles(cwd, baseRef, headRef)
	files := changedFiles
	if len(files) == 0 {
		files = gitutil.ListTrackedTerraformFiles(cwd)
	}
	builders := map[string]*builder{}

	for _, file := range files {
		if !isCandidateSource(file) {
			continue
		}
		oldText, _ := gitutil.ReadFileAtRef(cwd, baseRef, file)
		newText, _ := gitutil.ReadFileAtRef(cwd, headRef, file)
		ws := workspace.ForFile(workspaces, file)

		if strings.HasSuffix(file, ".terraform.lock.hcl") && cfg.CandidateDetection.Lockfile {
			addProviderLockCandidates(builders, oldText, newText, file, ws)
		}
		if isTerraformModuleFile(file) && cfg.CandidateDetection.Providers {
			addProviderRequirementCandidates(builders, oldText, newText, file, ws)
		}
		if isTerraformModuleFile(file) && cfg.CandidateDetection.Modules {
			addModuleCandidates(builders, oldText, newText, file, ws)
		}
		if strings.HasSuffix(file, ".terraform-version") || strings.HasSuffix(file, ".tofu-version") {
			addTerraformCoreCandidate(builders, oldText, newText, file, ws)
		}
	}

	if len(changedFiles) > 0 && cfg.CandidateDetection.LocalModules {
		addLocalModuleContentCandidates(builders, cwd, changedFiles, workspaces, baseRef, headRef)
	}

	keys := make([]string, 0, len(builders))
	for key := range builders {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]domain.Candidate, 0, len(keys))
	for index, key := range keys {
		candidate := builders[key].Candidate
		if candidate.ID == "" {
			candidate.ID = "cand-" + leftPad(index+1, 3)
		}
		candidate.AffectedWorkspaces = sortedSet(builders[key].affected)
		candidate.DetectedFrom = dedupeLocations(candidate.DetectedFrom)
		result = append(result, candidate)
	}
	return Result{ChangedFiles: files, Candidates: result}
}

func addProviderLockCandidates(candidates map[string]*builder, oldText, newText, file string, ws domain.Workspace) {
	oldProviders := parseLockfileProviders(oldText)
	newProviders := parseLockfileProviders(newText)
	for source, next := range newProviders {
		previous, ok := oldProviders[source]
		if !ok || previous.version == next.version {
			continue
		}
		upsert(candidates, providerCandidateKey(source), domain.Candidate{
			Kind:         "provider",
			Name:         lastPart(source),
			Source:       source,
			FromVersion:  previous.version,
			ToVersion:    next.version,
			SemverJump:   semver.Jump(previous.version, next.version),
			DetectedFrom: []domain.SourceLocation{{File: file, Line: next.line}},
		}, ws.ID)
	}
}

func addProviderRequirementCandidates(candidates map[string]*builder, oldText, newText, file string, ws domain.Workspace) {
	oldModel, _ := hclrefs.ParseText(oldText, file)
	newModel, _ := hclrefs.ParseText(newText, file)
	for name, next := range newModel.RequiredProviders {
		previous, ok := oldModel.RequiredProviders[name]
		if !ok {
			continue
		}
		if previous.Source == next.Source && previous.VersionConstraint == next.VersionConstraint {
			continue
		}
		source := next.Source
		if source == "" {
			source = previous.Source
		}
		fromVersion := semver.VersionFromConstraint(previous.VersionConstraint)
		toVersion := semver.VersionFromConstraint(next.VersionConstraint)
		upsert(candidates, providerCandidateKey(source), domain.Candidate{
			Kind:           "provider",
			Name:           name,
			Source:         source,
			FromVersion:    fromVersion,
			ToVersion:      toVersion,
			FromConstraint: previous.VersionConstraint,
			ToConstraint:   next.VersionConstraint,
			SemverJump:     semver.Jump(fromVersion, toVersion),
			DetectedFrom:   []domain.SourceLocation{{File: file, Line: next.Line}},
		}, ws.ID)
	}
}

func addModuleCandidates(candidates map[string]*builder, oldText, newText, file string, ws domain.Workspace) {
	oldModel, _ := hclrefs.ParseText(oldText, file)
	newModel, _ := hclrefs.ParseText(newText, file)
	oldModules := map[string]hclrefs.Module{}
	for _, module := range oldModel.Modules {
		oldModules[module.Name] = module
	}
	for _, next := range newModel.Modules {
		previous, ok := oldModules[next.Name]
		if !ok {
			continue
		}
		if previous.Source == next.Source && previous.Version == next.Version && previous.Ref == next.Ref {
			continue
		}
		fromVersion := firstNonEmpty(previous.Version, previous.Ref)
		toVersion := firstNonEmpty(next.Version, next.Ref)
		upsert(candidates, "module:"+ws.ID+":"+next.Name, domain.Candidate{
			Kind:         "module",
			Name:         next.Name,
			Source:       firstNonEmpty(next.Source, previous.Source),
			ModuleCall:   "module." + next.Name,
			FromVersion:  fromVersion,
			ToVersion:    toVersion,
			SemverJump:   semver.Jump(fromVersion, toVersion),
			Workspace:    ws.ID,
			DetectedFrom: []domain.SourceLocation{{File: file, Line: next.Line}},
		}, ws.ID)
	}
}

func addTerraformCoreCandidate(candidates map[string]*builder, oldText, newText, file string, ws domain.Workspace) {
	previous := strings.TrimSpace(oldText)
	next := strings.TrimSpace(newText)
	if previous == "" || next == "" || previous == next {
		return
	}
	name := "terraform"
	if strings.Contains(filepath.Base(file), "tofu") {
		name = "opentofu"
	}
	upsert(candidates, "terraform_core:"+filepath.Base(file), domain.Candidate{
		Kind:         "terraform_core",
		Name:         name,
		Source:       filepath.Base(file),
		FromVersion:  previous,
		ToVersion:    next,
		SemverJump:   semver.Jump(previous, next),
		DetectedFrom: []domain.SourceLocation{{File: file, Line: 1}},
	}, ws.ID)
}

func addLocalModuleContentCandidates(candidates map[string]*builder, cwd string, changedFiles []string, workspaces []domain.Workspace, baseRef, headRef string) {
	for _, ws := range workspaces {
		model, err := hclrefs.ParseRoot(ws.AbsolutePath)
		if err != nil {
			continue
		}
		for _, module := range model.Modules {
			if !isLocalSource(module.Source) {
				continue
			}
			modulePath, err := filepath.Rel(cwd, filepath.Join(ws.AbsolutePath, module.Source))
			if err != nil {
				continue
			}
			modulePath = filepath.ToSlash(modulePath)
			changedModuleFiles := changedModuleFiles(changedFiles, modulePath)
			if len(changedModuleFiles) == 0 {
				continue
			}
			locations := make([]domain.SourceLocation, 0, len(changedModuleFiles))
			for _, file := range changedModuleFiles {
				locations = append(locations, domain.SourceLocation{File: file, Line: 1})
			}
			upsert(candidates, "module-local:"+ws.ID+":"+module.Name, domain.Candidate{
				Kind:         "module",
				Name:         module.Name,
				Source:       module.Source,
				ModuleCall:   module.Address,
				FromVersion:  baseRef,
				ToVersion:    headRef,
				SemverJump:   "unknown",
				Workspace:    ws.ID,
				LocalPath:    modulePath,
				ConsumerRoot: ws.Path,
				DetectedFrom: locations,
			}, ws.ID)
		}
	}
}

type lockProvider struct {
	version string
	line    int
}

var lockProviderPattern = regexp.MustCompile(`(?s)provider\s+"([^"]+)"\s*\{(.*?)\n\}`)
var lockVersionPattern = regexp.MustCompile(`\bversion\s*=\s*"([^"]+)"`)

func parseLockfileProviders(source string) map[string]lockProvider {
	result := map[string]lockProvider{}
	matches := lockProviderPattern.FindAllStringSubmatchIndex(source, -1)
	for _, match := range matches {
		body := source[match[4]:match[5]]
		versionMatch := lockVersionPattern.FindStringSubmatch(body)
		if versionMatch == nil {
			continue
		}
		name := source[match[2]:match[3]]
		result[name] = lockProvider{
			version: versionMatch[1],
			line:    strings.Count(source[:match[0]], "\n") + 1,
		}
	}
	return result
}

func upsert(candidates map[string]*builder, key string, candidate domain.Candidate, workspaceID string) {
	existing, ok := candidates[key]
	if !ok {
		candidate.ID = sanitizeID(key)
		candidates[key] = &builder{Candidate: candidate, affected: map[string]bool{workspaceID: true}}
		return
	}
	existing.DetectedFrom = append(existing.DetectedFrom, candidate.DetectedFrom...)
	if existing.FromVersion == "" {
		existing.FromVersion = candidate.FromVersion
	}
	if existing.ToVersion == "" {
		existing.ToVersion = candidate.ToVersion
	}
	existing.affected[workspaceID] = true
}

func providerCandidateKey(source string) string {
	return "provider:" + source
}

func isCandidateSource(file string) bool {
	return isTerraformModuleFile(file) ||
		strings.HasSuffix(file, ".terraform.lock.hcl") ||
		strings.HasSuffix(file, ".terraform-version") ||
		strings.HasSuffix(file, ".tofu-version")
}

func isTerraformModuleFile(file string) bool {
	return strings.HasSuffix(file, ".tf") || strings.HasSuffix(file, ".tf.json")
}

func isLocalSource(source string) bool {
	return strings.HasPrefix(source, "./") || strings.HasPrefix(source, "../") || filepath.IsAbs(source)
}

func changedModuleFiles(files []string, modulePath string) []string {
	var result []string
	for _, file := range files {
		if !isTerraformModuleFile(file) {
			continue
		}
		if file == modulePath || strings.HasPrefix(file, modulePath+"/") {
			result = append(result, file)
		}
	}
	return result
}

func dedupeLocations(locations []domain.SourceLocation) []domain.SourceLocation {
	seen := map[string]bool{}
	var result []domain.SourceLocation
	for _, location := range locations {
		key := location.File + ":" + leftPad(location.Line, 0)
		if seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, location)
	}
	return result
}

func sortedSet(values map[string]bool) []string {
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func sanitizeID(value string) string {
	return strings.Trim(regexp.MustCompile(`[^A-Za-z0-9_-]+`).ReplaceAllString(value, "-"), "-")
}

func leftPad(value, width int) string {
	text := ""
	if value == 0 && width == 0 {
		return "0"
	}
	for value > 0 {
		text = string(rune('0'+value%10)) + text
		value /= 10
	}
	if text == "" {
		text = "0"
	}
	for len(text) < width {
		text = "0" + text
	}
	return text
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func lastPart(value string) string {
	parts := strings.Split(value, "/")
	if len(parts) == 0 {
		return value
	}
	return parts[len(parts)-1]
}
