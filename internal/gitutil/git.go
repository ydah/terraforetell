package gitutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func IsRepository(cwd string) bool {
	cmd := exec.Command("git", "rev-parse", "--is-inside-work-tree")
	cmd.Dir = cwd
	return cmd.Run() == nil
}

func DiffFiles(cwd, baseRef, headRef string) []string {
	if !IsRepository(cwd) || baseRef == "" || headRef == "" {
		return nil
	}
	if headRef == "WORKTREE" {
		result, ok := run(cwd, "git", "diff", "--name-only", "--diff-filter=ACMRT", baseRef)
		if !ok {
			return nil
		}
		return splitLines(result)
	}
	if baseRef == "WORKTREE" {
		result, ok := run(cwd, "git", "diff", "--name-only", "--diff-filter=ACMRT", headRef)
		if !ok {
			return nil
		}
		return splitLines(result)
	}
	result, ok := run(cwd, "git", "diff", "--name-only", "--diff-filter=ACMRT", baseRef+"..."+headRef)
	if !ok {
		result, ok = run(cwd, "git", "diff", "--name-only", "--diff-filter=ACMRT", baseRef, headRef)
	}
	if !ok {
		return nil
	}
	return splitLines(result)
}

func ReadFileAtRef(cwd, ref, relativeFile string) (string, bool) {
	if ref == "" || ref == "WORKTREE" || !IsRepository(cwd) {
		bytes, err := os.ReadFile(filepath.Join(cwd, relativeFile))
		return string(bytes), err == nil
	}
	result, ok := run(cwd, "git", "show", ref+":"+relativeFile)
	return result, ok
}

func ListFilesAtRef(cwd, ref, relativeDirectory string) []string {
	if ref == "" || ref == "WORKTREE" || !IsRepository(cwd) {
		files, _ := listFiles(filepath.Join(cwd, relativeDirectory))
		result := make([]string, 0, len(files))
		for _, file := range files {
			relative, err := filepath.Rel(cwd, file)
			if err == nil {
				result = append(result, filepath.ToSlash(relative))
			}
		}
		return result
	}
	result, ok := run(cwd, "git", "ls-tree", "-r", "--name-only", ref, "--", relativeDirectory)
	if !ok {
		return nil
	}
	return splitLines(result)
}

func MaterializePathAtRef(cwd, ref, relativeDirectory, destination string) (string, error) {
	if err := os.MkdirAll(destination, 0o755); err != nil {
		return "", err
	}
	files := ListFilesAtRef(cwd, ref, relativeDirectory)
	for _, file := range files {
		relativeToRoot, err := filepath.Rel(relativeDirectory, file)
		if err != nil {
			continue
		}
		target := filepath.Join(destination, relativeToRoot)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", err
		}
		if ref == "" || ref == "WORKTREE" || !IsRepository(cwd) {
			if err := copyFile(filepath.Join(cwd, file), target); err != nil {
				return "", err
			}
			continue
		}
		contents, ok := ReadFileAtRef(cwd, ref, file)
		if ok {
			if err := os.WriteFile(target, []byte(contents), 0o644); err != nil {
				return "", err
			}
		}
	}
	return destination, nil
}

func ListTrackedTerraformFiles(cwd string) []string {
	if IsRepository(cwd) {
		result, ok := run(cwd, "git", "ls-files")
		if ok {
			return filterTerraformRelated(splitLines(result))
		}
	}
	files, _ := listFiles(cwd)
	relative := make([]string, 0, len(files))
	for _, file := range files {
		path, err := filepath.Rel(cwd, file)
		if err == nil {
			relative = append(relative, filepath.ToSlash(path))
		}
	}
	return filterTerraformRelated(relative)
}

func IsTerraformRelated(file string) bool {
	return strings.HasSuffix(file, ".tf") ||
		strings.HasSuffix(file, ".tf.json") ||
		strings.HasSuffix(file, ".terraform.lock.hcl") ||
		strings.HasSuffix(file, ".terraform-version") ||
		strings.HasSuffix(file, ".tofu-version")
}

func run(cwd, name string, args ...string) (string, bool) {
	cmd := exec.Command(name, args...)
	cmd.Dir = cwd
	output, err := cmd.Output()
	if err != nil {
		return "", false
	}
	return string(output), true
}

func splitLines(value string) []string {
	var result []string
	for _, line := range strings.Split(value, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			result = append(result, line)
		}
	}
	return result
}

func filterTerraformRelated(files []string) []string {
	var result []string
	for _, file := range files {
		if IsTerraformRelated(file) {
			result = append(result, file)
		}
	}
	return result
}

func listFiles(root string) ([]string, error) {
	var results []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", ".terraform", "node_modules":
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type().IsRegular() {
			results = append(results, path)
		}
		return nil
	})
	return results, err
}

func copyFile(source, target string) error {
	bytes, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	return os.WriteFile(target, bytes, 0o644)
}
