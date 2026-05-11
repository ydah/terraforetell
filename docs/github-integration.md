# GitHub Integration

TerraForetell can render or upsert a pull request comment from a generated JSON report.

Render locally:

```bash
node ./bin/terraforetell.js render-pr-comment --report .terraforetell/out/report.json
```

Upsert a PR comment:

```bash
GITHUB_TOKEN=... node ./bin/terraforetell.js github-comment \
  --report .terraforetell/out/report.json \
  --repo owner/repo \
  --pr 123
```

In GitHub Actions, `--repo`, `--pr`, and `--token` are inferred from `GITHUB_REPOSITORY`, `GITHUB_EVENT_PATH`, and `GITHUB_TOKEN`.

Use `--dry-run` to print the body without calling GitHub:

```bash
node ./bin/terraforetell.js github-comment \
  --report .terraforetell/out/report.json \
  --dry-run
```
