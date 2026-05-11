# GitHub Integration

TerraForetell can render or upsert a pull request comment from a generated JSON report.

Render locally:

```bash
terraforetell render-pr-comment --report .terraforetell/out/report.json
```

Upsert a PR comment:

```bash
GITHUB_TOKEN=... terraforetell github-comment \
  --report .terraforetell/out/report.json \
  --repo owner/repo \
  --pr 123
```

In GitHub Actions, `--repo`, `--pr`, and `--token` are inferred from `GITHUB_REPOSITORY`, `GITHUB_EVENT_PATH`, and `GITHUB_TOKEN`.

Use `--dry-run` to print the body without calling GitHub:

```bash
terraforetell github-comment \
  --report .terraforetell/out/report.json \
  --dry-run
```

For repository-local workflows before a release binary is installed, build the CLI first:

```bash
mkdir -p .terraforetell/bin
go build -o .terraforetell/bin/terraforetell ./cmd/terraforetell
.terraforetell/bin/terraforetell analyze --base-ref origin/main --head-ref HEAD --plan-mode full
```
