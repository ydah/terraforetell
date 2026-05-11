package workspace

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ydah/terraforetell/internal/config"
	"github.com/ydah/terraforetell/internal/domain"
)

func Resolve(cwd string, cfg config.Config, changedFiles []string, selected []string) []domain.Workspace {
	selectedSet := set(selected)
	if len(cfg.Workspaces) > 0 {
		var configured []domain.Workspace
		for _, workspace := range cfg.Workspaces {
			if len(selectedSet) > 0 && !selectedSet[workspace.ID] {
				continue
			}
			if workspace.AbsolutePath == "" {
				workspace.AbsolutePath = filepath.Join(cwd, workspace.Path)
			}
			configured = append(configured, workspace)
		}
		return configured
	}

	changedDirectories := map[string]bool{}
	for _, file := range changedFiles {
		if strings.HasSuffix(file, ".tf") || strings.HasSuffix(file, ".tf.json") {
			changedDirectories[normalize(filepath.Dir(file))] = true
		}
	}

	terraformFiles := terraformFiles(cwd, cfg.IgnorePaths)
	directories := map[string]bool{}
	for _, file := range terraformFiles {
		directory := normalize(filepath.Dir(file))
		if directory == "" {
			directory = "."
		}
		directories[directory] = true
	}

	candidates := make([]string, 0, len(directories))
	for directory := range directories {
		if len(changedDirectories) == 0 || overlapsChangedDirectory(directory, changedDirectories) {
			candidates = append(candidates, directory)
		}
	}
	sort.Strings(candidates)
	if len(candidates) == 0 {
		candidates = []string{"."}
	}

	var resolved []domain.Workspace
	for _, directory := range candidates {
		id := workspaceID(directory)
		if len(selectedSet) > 0 && !selectedSet[id] {
			continue
		}
		absolute := filepath.Join(cwd, directory)
		if info, err := os.Stat(absolute); err != nil || !info.IsDir() {
			continue
		}
		resolved = append(resolved, domain.Workspace{
			ID:            id,
			Path:          directory,
			AbsolutePath:  absolute,
			Criticality:   "medium",
			Owners:        []string{},
			BackendConfig: []string{},
			VarFiles:      []string{},
			Env:           map[string]string{},
			Inferred:      true,
		})
	}
	if len(resolved) > 0 {
		return resolved
	}
	return []domain.Workspace{{
		ID:            "root",
		Path:          ".",
		AbsolutePath:  cwd,
		Criticality:   "medium",
		Owners:        []string{},
		BackendConfig: []string{},
		VarFiles:      []string{},
		Env:           map[string]string{},
		Inferred:      true,
	}}
}

func ForFile(workspaces []domain.Workspace, file string) domain.Workspace {
	normalized := normalize(file)
	sorted := append([]domain.Workspace{}, workspaces...)
	sort.Slice(sorted, func(i, j int) bool { return len(sorted[i].Path) > len(sorted[j].Path) })
	for _, workspace := range sorted {
		if workspace.Path == "." {
			return workspace
		}
		workspacePath := normalize(workspace.Path)
		if normalized == workspacePath || strings.HasPrefix(normalized, workspacePath+"/") {
			return workspace
		}
	}
	if len(sorted) > 0 {
		return sorted[0]
	}
	return domain.Workspace{ID: "root", Path: ".", Criticality: "medium"}
}

func terraformFiles(cwd string, ignored []string) []string {
	var results []string
	_ = filepath.WalkDir(cwd, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", ".terraform":
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		relative, err := filepath.Rel(cwd, path)
		if err != nil {
			return nil
		}
		relative = normalize(relative)
		if (!strings.HasSuffix(relative, ".tf") && !strings.HasSuffix(relative, ".tf.json")) || pathMatchesAny(relative, ignored) {
			return nil
		}
		results = append(results, relative)
		return nil
	})
	return results
}

func overlapsChangedDirectory(directory string, changed map[string]bool) bool {
	for changedDirectory := range changed {
		if changedDirectory == directory ||
			strings.HasPrefix(changedDirectory, directory+"/") ||
			strings.HasPrefix(directory, changedDirectory+"/") {
			return true
		}
	}
	return false
}

func pathMatchesAny(path string, patterns []string) bool {
	path = normalize(path)
	for _, pattern := range patterns {
		pattern = normalize(pattern)
		if pattern == path {
			return true
		}
		trimmed := strings.Trim(pattern, "*")
		trimmed = strings.Trim(trimmed, "/")
		if trimmed != "" && (strings.Contains(path, "/"+trimmed+"/") || strings.HasPrefix(path, trimmed+"/")) {
			return true
		}
	}
	return false
}

func workspaceID(directory string) string {
	if directory == "" || directory == "." {
		return "root"
	}
	replacer := func(r rune) rune {
		if r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '.' || r == '-' {
			return r
		}
		return '-'
	}
	return strings.Trim(strings.Map(replacer, directory), "-")
}

func normalize(path string) string {
	if path == "." {
		return "."
	}
	return filepath.ToSlash(filepath.Clean(path))
}

func set(values []string) map[string]bool {
	result := map[string]bool{}
	for _, value := range values {
		if value != "" {
			result[value] = true
		}
	}
	return result
}
