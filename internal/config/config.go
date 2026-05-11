package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/ydah/terraforetell/internal/domain"
	"gopkg.in/yaml.v3"
)

type Config struct {
	Version            int                `json:"version" yaml:"version"`
	Terraform          Terraform          `json:"terraform" yaml:"terraform"`
	Workspaces         []domain.Workspace `json:"workspaces" yaml:"workspaces"`
	IgnorePaths        []string           `json:"ignore_paths" yaml:"ignore_paths"`
	CandidateDetection CandidateDetection `json:"candidate_detection" yaml:"candidate_detection"`
	Analysis           Analysis           `json:"analysis" yaml:"analysis"`
	Redaction          Redaction          `json:"redaction" yaml:"redaction"`
	Policy             Policy             `json:"policy" yaml:"policy"`
	Rulepacks          []string           `json:"rulepacks" yaml:"rulepacks"`
	Report             Report             `json:"report" yaml:"report"`
	CWD                string             `json:"-" yaml:"-"`
}

type Terraform struct {
	Binary         string        `json:"binary" yaml:"binary"`
	PluginCacheDir string        `json:"plugin_cache_dir" yaml:"plugin_cache_dir"`
	DefaultArgs    TerraformArgs `json:"default_args" yaml:"default_args"`
}

type TerraformArgs struct {
	Init []string `json:"init" yaml:"init"`
	Plan []string `json:"plan" yaml:"plan"`
}

type CandidateDetection struct {
	Providers    bool `json:"providers" yaml:"providers"`
	Modules      bool `json:"modules" yaml:"modules"`
	Lockfile     bool `json:"lockfile" yaml:"lockfile"`
	LocalModules bool `json:"local_modules" yaml:"local_modules"`
}

type Analysis struct {
	Refresh             bool `json:"refresh" yaml:"refresh"`
	SchemaDiff          bool `json:"schema_diff" yaml:"schema_diff"`
	ModuleAPIDiff       bool `json:"module_api_diff" yaml:"module_api_diff"`
	IncludeReleaseNotes bool `json:"include_release_notes" yaml:"include_release_notes"`
}

type Redaction struct {
	Enabled                     bool     `json:"enabled" yaml:"enabled"`
	AdditionalSensitivePatterns []string `json:"additional_sensitive_patterns" yaml:"additional_sensitive_patterns"`
}

type Policy struct {
	FailOn            []PolicyRule `json:"fail_on" yaml:"fail_on"`
	MaxUnknownImpacts int          `json:"max_unknown_impacts" yaml:"max_unknown_impacts"`
}

type PolicyRule struct {
	Severity             string `json:"severity" yaml:"severity"`
	WorkspaceCriticality string `json:"workspace_criticality" yaml:"workspace_criticality"`
}

type Report struct {
	SARIF SARIFReport `json:"sarif" yaml:"sarif"`
}

type SARIFReport struct {
	Enabled bool `json:"enabled" yaml:"enabled"`
}

func Default() Config {
	return Config{
		Version: 1,
		Terraform: Terraform{
			Binary: "terraform",
			DefaultArgs: TerraformArgs{
				Init: []string{"-input=false"},
				Plan: []string{"-input=false", "-lock-timeout=60s"},
			},
		},
		IgnorePaths: []string{
			"**/.terraform/**",
			".terraform/**",
			"**/examples/**",
			"examples/**",
			"**/test/**",
			"test/**",
		},
		CandidateDetection: CandidateDetection{
			Providers:    true,
			Modules:      true,
			Lockfile:     true,
			LocalModules: true,
		},
		Analysis: Analysis{
			Refresh:       true,
			SchemaDiff:    true,
			ModuleAPIDiff: true,
		},
		Redaction: Redaction{
			Enabled:                     true,
			AdditionalSensitivePatterns: []string{"(?i)password", "(?i)secret", "(?i)token"},
		},
		Policy: Policy{
			FailOn: []PolicyRule{
				{Severity: "critical"},
				{Severity: "high", WorkspaceCriticality: "critical"},
			},
			MaxUnknownImpacts: 5,
		},
		Report: Report{SARIF: SARIFReport{Enabled: true}},
	}
}

func Load(cwd, configPath string) (Config, error) {
	cfg := Default()
	file := configPath
	if file == "" {
		file = filepath.Join(cwd, ".terraforetell.yaml")
	} else if !filepath.IsAbs(file) {
		file = filepath.Join(cwd, file)
	}
	bytes, err := os.ReadFile(file)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Normalize(cfg, cwd), nil
		}
		return Config{}, err
	}
	if filepath.Ext(file) == ".json" {
		if err := json.Unmarshal(bytes, &cfg); err != nil {
			return Config{}, err
		}
	} else if err := yaml.Unmarshal(bytes, &cfg); err != nil {
		return Config{}, err
	}
	return Normalize(cfg, cwd), nil
}

func Normalize(cfg Config, cwd string) Config {
	cfg.CWD = cwd
	for i := range cfg.Workspaces {
		workspace := &cfg.Workspaces[i]
		if workspace.ID == "" {
			workspace.ID = workspace.Path
		}
		if workspace.ID == "" {
			workspace.ID = "root"
		}
		if workspace.Path == "" {
			workspace.Path = "."
		}
		if workspace.Criticality == "" {
			workspace.Criticality = "medium"
		}
		if workspace.Owners == nil {
			workspace.Owners = []string{}
		}
		if workspace.BackendConfig == nil {
			workspace.BackendConfig = []string{}
		}
		if workspace.VarFiles == nil {
			workspace.VarFiles = []string{}
		}
		if workspace.Env == nil {
			workspace.Env = map[string]string{}
		}
		workspace.AbsolutePath = filepath.Join(cwd, workspace.Path)
	}
	if cfg.Terraform.Binary == "" {
		cfg.Terraform.Binary = "terraform"
	}
	if cfg.Terraform.DefaultArgs.Init == nil {
		cfg.Terraform.DefaultArgs.Init = []string{"-input=false"}
	}
	if cfg.Terraform.DefaultArgs.Plan == nil {
		cfg.Terraform.DefaultArgs.Plan = []string{"-input=false", "-lock-timeout=60s"}
	}
	return cfg
}
