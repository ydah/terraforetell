# TerraForetell

TerraForetell is a CLI for forecasting Terraform provider and module upgrade impact. This repository currently contains a dependency-free Node.js MVP that follows the design in `terraforetell_spec.md`.

## Commands

```bash
terraforetell analyze \
  --base-ref origin/main \
  --head-ref HEAD \
  --config .terraforetell.yaml \
  --out-dir .terraforetell/out \
  --format json,markdown,sarif
```

Useful focused commands:

```bash
terraforetell schema-diff --old old.providers.schema.json --new new.providers.schema.json --hcl-root envs/prod/network
terraforetell module-diff --old-root /tmp/module-v2 --new-root /tmp/module-v3 --consumer-root envs/prod/network --module-call module.vpc
terraforetell render-pr-comment --report .terraforetell/out/report.json
terraforetell github-comment --report .terraforetell/out/report.json --repo owner/repo --pr 123
terraforetell release-notes --provider registry.terraform.io/hashicorp/aws --from 5.72.1 --to 6.0.0
terraforetell suggest-fixes --report .terraforetell/out/report.json --rulepack rulepacks/aws.yaml --hcl-root .
```

`analyze` defaults to `--plan-mode hcl-only` so it will not contact Terraform backends by accident. Use `--plan-mode full` to run `terraform init`, `terraform providers schema -json`, `terraform plan`, and `terraform show -json` in temporary git worktrees.

## Implemented MVP

- Provider/module/core upgrade candidate detection from Terraform files and lockfiles.
- Workspace resolution from `.terraforetell.yaml` or Terraform root directories.
- Terraform plan JSON normalization with sensitive and unknown value redaction.
- Baseline vs target plan impact detection for create/update/delete/replace/read.
- Provider schema diff with HCL usage locations.
- Local module API diff for variables, outputs, provider requirements, and Terraform version constraints.
- JSON, Markdown, and SARIF report rendering.
- GitHub pull request comment upsert support.
- Provider release note lookup via GitHub Releases.
- Safe rulepack-backed attribute rename suggestions as unified diff output.

See [docs/github-integration.md](docs/github-integration.md) for CI usage.

## Development

```bash
npm test
npm run check
```
