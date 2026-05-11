package terraformrunner

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ydah/terraforetell/internal/config"
	"github.com/ydah/terraforetell/internal/domain"
	"github.com/ydah/terraforetell/internal/gitutil"
)

type Result struct {
	Artifacts   map[string]WorkspaceArtifacts
	Diagnostics []string
}

type WorkspaceArtifacts struct {
	Base RunResult
	Head RunResult
}

type RunResult struct {
	InitStatus     string
	SchemaStatus   string
	PlanStatus     string
	SchemaJSONPath string
	PlanJSONPath   string
	Diagnostics    []string
}

type Options struct {
	CWD        string
	Config     config.Config
	BaseRef    string
	HeadRef    string
	Workspaces []domain.Workspace
	OutDir     string
}

type checkout struct {
	path     string
	worktree bool
}

func Run(options Options) Result {
	if !gitutil.IsRepository(options.CWD) {
		return Result{
			Artifacts:   map[string]WorkspaceArtifacts{},
			Diagnostics: []string{"Terraform runner skipped: base/head checkout requires a git repository."},
		}
	}
	tempRoot, err := os.MkdirTemp("", "terraforetell-")
	if err != nil {
		return Result{Artifacts: map[string]WorkspaceArtifacts{}, Diagnostics: []string{"Terraform runner skipped: " + err.Error()}}
	}
	diagnostics := []string{}
	artifacts := map[string]WorkspaceArtifacts{}
	checkouts := map[string]*checkout{
		"base": checkoutRef(options.CWD, tempRoot, options.BaseRef, "base", &diagnostics),
		"head": checkoutRef(options.CWD, tempRoot, options.HeadRef, "head", &diagnostics),
	}
	defer removeWorktrees(options.CWD, checkouts)

	for _, workspace := range options.Workspaces {
		workspaceArtifacts := WorkspaceArtifacts{}
		if checkouts["base"] != nil {
			workspaceArtifacts.Base = runWorkspace(checkouts["base"].path, workspace, "base", options.Config, options.OutDir)
			diagnostics = append(diagnostics, workspaceArtifacts.Base.Diagnostics...)
		}
		if checkouts["head"] != nil {
			workspaceArtifacts.Head = runWorkspace(checkouts["head"].path, workspace, "head", options.Config, options.OutDir)
			diagnostics = append(diagnostics, workspaceArtifacts.Head.Diagnostics...)
		}
		artifacts[workspace.ID] = workspaceArtifacts
	}
	return Result{Artifacts: artifacts, Diagnostics: diagnostics}
}

func checkoutRef(cwd, tempRoot, ref, label string, diagnostics *[]string) *checkout {
	if ref == "" || ref == "WORKTREE" {
		return &checkout{path: cwd}
	}
	destination := filepath.Join(tempRoot, label)
	cmd := exec.Command("git", "worktree", "add", "--detach", destination, ref)
	cmd.Dir = cwd
	output, err := cmd.CombinedOutput()
	if err != nil {
		*diagnostics = append(*diagnostics, "Terraform runner checkout failed for "+label+" "+ref+": "+strings.TrimSpace(string(output)))
		return nil
	}
	return &checkout{path: destination, worktree: true}
}

func removeWorktrees(cwd string, checkouts map[string]*checkout) {
	for _, checkout := range checkouts {
		if checkout == nil || !checkout.worktree {
			continue
		}
		cmd := exec.Command("git", "worktree", "remove", "--force", checkout.path)
		cmd.Dir = cwd
		_ = cmd.Run()
	}
}

func runWorkspace(root string, workspace domain.Workspace, label string, cfg config.Config, outDir string) RunResult {
	workspacePath := filepath.Join(root, workspace.Path)
	artifactDir := filepath.Join(outDir, "artifacts", label, workspace.ID)
	if err := os.MkdirAll(artifactDir, 0o755); err != nil {
		return RunResult{
			InitStatus:   "skipped",
			SchemaStatus: "skipped",
			PlanStatus:   "skipped",
			Diagnostics:  []string{workspace.ID + "/" + label + ": artifact directory failed: " + err.Error()},
		}
	}

	env := environment(root, workspace, cfg)
	initArgs := append([]string{}, cfg.Terraform.DefaultArgs.Init...)
	for _, file := range workspace.BackendConfig {
		initArgs = append(initArgs, "-backend-config="+file)
	}
	init := runCommand(cfg.Terraform.Binary, append([]string{"init"}, initArgs...), workspacePath, env)
	if !init.ok {
		return RunResult{
			InitStatus:   "failed",
			SchemaStatus: "skipped",
			PlanStatus:   "skipped",
			Diagnostics:  []string{workspace.ID + "/" + label + ": terraform init failed: " + init.stderr},
		}
	}

	result := RunResult{InitStatus: "success"}
	schema := runCommand(cfg.Terraform.Binary, []string{"providers", "schema", "-json"}, workspacePath, env)
	if schema.ok {
		result.SchemaStatus = "success"
		result.SchemaJSONPath = filepath.Join(artifactDir, "providers.schema.json")
		if err := os.WriteFile(result.SchemaJSONPath, []byte(schema.stdout), 0o644); err != nil {
			result.SchemaStatus = "failed"
			result.Diagnostics = append(result.Diagnostics, workspace.ID+"/"+label+": providers schema artifact write failed: "+err.Error())
		}
	} else {
		result.SchemaStatus = "failed"
		result.Diagnostics = append(result.Diagnostics, workspace.ID+"/"+label+": terraform providers schema failed: "+schema.stderr)
	}

	planPath := filepath.Join(artifactDir, "tfplan.binary")
	planArgs := append([]string{}, cfg.Terraform.DefaultArgs.Plan...)
	planArgs = append(planArgs, "-out="+planPath)
	for _, file := range workspace.VarFiles {
		planArgs = append(planArgs, "-var-file="+file)
	}
	if !cfg.Analysis.Refresh {
		planArgs = append(planArgs, "-refresh=false")
	}
	plan := runCommand(cfg.Terraform.Binary, append([]string{"plan"}, planArgs...), workspacePath, env)
	if !plan.ok {
		result.PlanStatus = "failed"
		result.Diagnostics = append(result.Diagnostics, workspace.ID+"/"+label+": terraform plan failed: "+plan.stderr)
		return result
	}

	show := runCommand(cfg.Terraform.Binary, []string{"show", "-json", planPath}, workspacePath, env)
	if !show.ok {
		result.PlanStatus = "failed"
		result.Diagnostics = append(result.Diagnostics, workspace.ID+"/"+label+": terraform show -json failed: "+show.stderr)
		return result
	}
	result.PlanStatus = "success"
	result.PlanJSONPath = filepath.Join(artifactDir, "tfplan.json")
	if err := os.WriteFile(result.PlanJSONPath, []byte(show.stdout), 0o644); err != nil {
		result.PlanStatus = "failed"
		result.Diagnostics = append(result.Diagnostics, workspace.ID+"/"+label+": plan JSON artifact write failed: "+err.Error())
	}
	return result
}

type commandResult struct {
	ok     bool
	stdout string
	stderr string
}

func runCommand(name string, args []string, cwd string, env []string) commandResult {
	cmd := exec.Command(name, args...)
	cmd.Dir = cwd
	cmd.Env = env
	stdout, stderr := strings.Builder{}, strings.Builder{}
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return commandResult{ok: err == nil, stdout: stdout.String(), stderr: strings.TrimSpace(stderr.String())}
}

func environment(root string, workspace domain.Workspace, cfg config.Config) []string {
	values := os.Environ()
	for key, value := range workspace.Env {
		values = append(values, key+"="+value)
	}
	if cfg.Terraform.PluginCacheDir != "" {
		values = append(values, "TF_PLUGIN_CACHE_DIR="+filepath.Join(root, cfg.Terraform.PluginCacheDir))
	}
	return values
}
