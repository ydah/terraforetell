import path from "node:path";
import { parseArgs, optionArray, optionList } from "./args.js";
import { detectCandidates } from "./candidates.js";
import { suggestFixes, renderUnifiedDiff, writePatchFile } from "./codemod.js";
import { runCommand } from "./command.js";
import { loadConfig } from "./config.js";
import { fileExists, readJSON, writeJSON, writeText } from "./files.js";
import { gitDiffFiles, listTrackedTerraformFiles, materializePathAtRef } from "./git.js";
import { githubContextFromEnv, upsertPullRequestComment } from "./github.js";
import { parseHCLRoot } from "./hcl.js";
import { diffModuleApi } from "./module_api.js";
import { resolveModulePair } from "./module_source.js";
import { comparePlans, normalizePlan, unknownPlanImpacts } from "./plan.js";
import { shouldBlock } from "./policy.js";
import { collectReleaseNotes, fetchProviderReleaseNotes } from "./release_notes.js";
import { createReport, renderMarkdown } from "./report.js";
import { renderSARIF } from "./sarif.js";
import { diffProviderSchemas } from "./schema.js";
import { runTerraformAnalysis } from "./terraform_runner.js";
import { resolveWorkspaces } from "./workspace.js";
import fs from "node:fs";
import os from "node:os";

export const runCLI = async (argv, io) => {
  const [command = "help", ...rest] = argv;
  const options = parseArgs(rest);

  try {
    if (command === "analyze") return await analyzeCommand(options, io);
    if (command === "schema-diff") return schemaDiffCommand(options, io);
    if (command === "module-diff") return await moduleDiffCommand(options, io);
    if (command === "render-pr-comment") return renderPRCommentCommand(options, io);
    if (command === "github-comment") return await githubCommentCommand(options, io);
    if (command === "release-notes") return await releaseNotesCommand(options, io);
    if (command === "suggest-fixes") return suggestFixesCommand(options, io);
    if (command === "apply-patch") return applyPatchCommand(options, io);
    if (command === "help" || command === "--help" || command === "-h") {
      io.stdout.write(helpText());
      return 0;
    }

    io.stderr.write(`Unknown command: ${command}\n\n${helpText()}`);
    return 2;
  } catch (error) {
    io.stderr.write(`${error.message}\n`);
    return error.exitCode ?? 4;
  }
};

const analyzeCommand = async (options, io) => {
  const cwd = io.cwd;
  const config = loadConfig(cwd, options.config);
  const baseRef = options.baseRef ?? "WORKTREE";
  const headRef = options.headRef ?? "WORKTREE";
  const outDir = path.resolve(cwd, options.outDir ?? ".terraforetell/out");
  const changedFiles =
    gitDiffFiles(cwd, baseRef, headRef).length > 0
      ? gitDiffFiles(cwd, baseRef, headRef)
      : listTrackedTerraformFiles(cwd);
  const workspaces = resolveWorkspaces(
    cwd,
    config,
    changedFiles,
    optionArray(options.workspace).map(String),
  );
  const { candidates } = detectCandidates({
    cwd,
    baseRef,
    headRef,
    config,
    workspaces,
  });
  const candidateIds = candidates.map((candidate) => candidate.id);
  const limitations = [];
  const impacts = [];
  const artifactMap = new Map();
  const planMode = options.planMode ?? "hcl-only";

  if (planMode === "full") {
    const runner = runTerraformAnalysis({
      cwd,
      config,
      baseRef,
      headRef,
      workspaces,
      outDir,
    });
    for (const diagnostic of runner.diagnostics) limitations.push(diagnostic);
    for (const [workspaceId, artifacts] of runner.artifacts.entries()) {
      artifactMap.set(workspaceId, artifacts);
    }
  }

  for (const workspace of workspaces) {
    const hclModel = safeParseHCLRoot(workspace.absolutePath, limitations);
    const artifacts = {
      ...(artifactMap.get(workspace.id) ?? {}),
      ...artifactPathsFromOptions(options, workspace),
    };

    const basePlanPath = artifacts.base?.planJsonPath;
    const headPlanPath = artifacts.head?.planJsonPath;
    if (basePlanPath && headPlanPath && fileExists(basePlanPath) && fileExists(headPlanPath)) {
      const planOptions = {
        workspaceId: workspace.id,
        ignorePaths: ignoredTagPaths(workspace),
        sensitivePatterns:
          config.redaction?.enabled === false
            ? []
            : config.redaction?.additional_sensitive_patterns ?? [],
      };
      const baseline = normalizePlan(readJSON(basePlanPath), planOptions);
      const target = normalizePlan(readJSON(headPlanPath), planOptions);
      impacts.push(
        ...comparePlans(baseline, target, {
          workspaceId: workspace.id,
          workspaceCriticality: workspace.criticality,
          candidateIds,
        }),
      );
      impacts.push(
        ...unknownPlanImpacts(target, {
          workspaceId: workspace.id,
          workspaceCriticality: workspace.criticality,
          candidateIds,
          maxUnknownImpacts: config.policy?.max_unknown_impacts ?? 5,
        }),
      );
    } else if (planMode !== "hcl-only") {
      limitations.push(`${workspace.id}: plan diff skipped because base/head plan JSON artifacts were not available.`);
    }

    const oldSchemaPath = artifacts.base?.schemaJsonPath;
    const newSchemaPath = artifacts.head?.schemaJsonPath;
    if (oldSchemaPath && newSchemaPath && fileExists(oldSchemaPath) && fileExists(newSchemaPath)) {
      impacts.push(
        ...diffProviderSchemas(readJSON(oldSchemaPath), readJSON(newSchemaPath), hclModel, {
          workspaceId: workspace.id,
          workspaceCriticality: workspace.criticality,
          candidateIds,
        }),
      );
    } else if (planMode !== "hcl-only" && config.analysis?.schema_diff !== false) {
      limitations.push(`${workspace.id}: provider schema diff skipped because old/new schema JSON artifacts were not available.`);
    }
  }

  if (options.oldModuleRoot && options.newModuleRoot) {
    const moduleResult = diffModuleApi({
      oldRoot: path.resolve(cwd, String(options.oldModuleRoot)),
      newRoot: path.resolve(cwd, String(options.newModuleRoot)),
      consumerRoot: options.consumerRoot
        ? path.resolve(cwd, String(options.consumerRoot))
        : workspaces[0]?.absolutePath,
      source: options.source,
      fromVersion: options.from,
      toVersion: options.to,
      moduleCall: options.moduleCall,
      workspaceId: workspaces[0]?.id,
      workspaceCriticality: workspaces[0]?.criticality,
    });
    impacts.push(...moduleResult.changes);
  } else if (config.analysis?.module_api_diff !== false) {
    impacts.push(
      ...autoLocalModuleImpacts({
        cwd,
        baseRef,
        headRef,
        candidates,
        workspaces,
      }),
    );
  }

  if (
    config.analysis?.module_api_diff !== false &&
    !options.oldModuleRoot &&
    !options.newModuleRoot &&
    candidates.filter((candidate) => candidate.kind === "module").length === 0
  ) {
    limitations.push("module API diff skipped unless --old-module-root and --new-module-root are provided.");
  }

  const releaseNotes = [];
  if (options.includeReleaseNotes || config.analysis?.include_release_notes === true) {
    const notes = await collectReleaseNotes({
      candidates,
      token: options.githubToken ?? process.env.GITHUB_TOKEN,
    });
    releaseNotes.push(...notes.releaseNotes);
    limitations.push(...notes.limitations);
  }

  const report = createReport({
    baseRef,
    headRef,
    candidates,
    workspaces,
    impacts,
    releaseNotes,
    limitations: dedupe(limitations),
  });

  writeReportOutputs(report, options, config, outDir);
  io.stdout.write(`${path.relative(cwd, outDir)}/report.json\n`);

  return shouldBlock(report, config) ? 1 : 0;
};

const schemaDiffCommand = (options, io) => {
  if (!options.old || !options.new) {
    throw Object.assign(new Error("schema-diff requires --old and --new"), { exitCode: 2 });
  }

  const hclModel = options.hclRoot
    ? safeParseHCLRoot(path.resolve(io.cwd, String(options.hclRoot)), [])
    : null;
  const impacts = diffProviderSchemas(
    readJSON(path.resolve(io.cwd, String(options.old))),
    readJSON(path.resolve(io.cwd, String(options.new))),
    hclModel,
    {
      workspaceId: options.workspaceId ?? "workspace",
      workspaceCriticality: options.workspaceCriticality ?? "medium",
    },
  );
  const report = createReport({
    baseRef: options.old,
    headRef: options.new,
    workspaces: [
      {
        id: options.workspaceId ?? "workspace",
        path: options.hclRoot ?? ".",
        criticality: options.workspaceCriticality ?? "medium",
      },
    ],
    impacts,
  });

  emitReport(report, options, io);
  return report.summary.critical > 0 || report.summary.high > 0 ? 1 : 0;
};

const moduleDiffCommand = async (options, io) => {
  const oldRoot = options.oldRoot ?? options.fromRoot;
  const newRoot = options.newRoot ?? options.toRoot;
  let resolvedOldRoot = oldRoot ? path.resolve(io.cwd, String(oldRoot)) : undefined;
  let resolvedNewRoot = newRoot ? path.resolve(io.cwd, String(newRoot)) : undefined;

  if ((!resolvedOldRoot || !resolvedNewRoot) && (options.source || options.oldSource || options.newSource)) {
    const pair = await resolveModulePair({
      source: options.source,
      oldSource: options.oldSource,
      newSource: options.newSource,
      fromVersion: options.from,
      toVersion: options.to,
      baseDir: io.cwd,
      cacheDir: options.cacheDir
        ? path.resolve(io.cwd, String(options.cacheDir))
        : path.resolve(io.cwd, ".terraforetell/module-cache"),
      token: options.token,
    });
    resolvedOldRoot = pair.oldResolved.root;
    resolvedNewRoot = pair.newResolved.root;
  }

  if (!resolvedOldRoot || !resolvedNewRoot) {
    throw Object.assign(
      new Error("module-diff requires --old-root/--new-root or --source with --from/--to"),
      { exitCode: 2 },
    );
  }

  const result = diffModuleApi({
    oldRoot: resolvedOldRoot,
    newRoot: resolvedNewRoot,
    consumerRoot: options.consumerRoot ? path.resolve(io.cwd, String(options.consumerRoot)) : undefined,
    source: options.source,
    fromVersion: options.from,
    toVersion: options.to,
    moduleCall: options.moduleCall,
    workspaceId: options.workspaceId ?? "workspace",
    workspaceCriticality: options.workspaceCriticality ?? "medium",
  });
  const report = createReport({
    baseRef: options.from,
    headRef: options.to,
    workspaces: [
      {
        id: options.workspaceId ?? "workspace",
        path: options.consumerRoot ?? ".",
        criticality: options.workspaceCriticality ?? "medium",
      },
    ],
    impacts: result.changes,
    limitations: result.semver.verdict === "SEMVER_VIOLATION" ? [JSON.stringify(result.semver)] : [],
  });

  emitReport(report, options, io);
  return report.summary.critical > 0 || report.summary.high > 0 ? 1 : 0;
};

const renderPRCommentCommand = (options, io) => {
  if (!options.report) {
    throw Object.assign(new Error("render-pr-comment requires --report"), { exitCode: 2 });
  }
  const report = readJSON(path.resolve(io.cwd, String(options.report)));
  io.stdout.write(renderMarkdown(report));
  return 0;
};

const githubCommentCommand = async (options, io) => {
  if (!options.report) {
    throw Object.assign(new Error("github-comment requires --report"), { exitCode: 2 });
  }
  const report = readJSON(path.resolve(io.cwd, String(options.report)));
  const context = githubContextFromEnv(process.env);
  const result = await upsertPullRequestComment({
    report,
    repo: options.repo ?? context.repo,
    prNumber: options.pr ?? options.prNumber ?? context.prNumber,
    token: options.token ?? context.token,
    marker: options.marker,
    dryRun: Boolean(options.dryRun),
  });

  if (options.dryRun) {
    io.stdout.write(result.body);
    return 0;
  }

  io.stdout.write(`${JSON.stringify({ action: result.action, id: result.id }, null, 2)}\n`);
  return 0;
};

const releaseNotesCommand = async (options, io) => {
  if (!options.provider && !options.source) {
    throw Object.assign(new Error("release-notes requires --provider or --source"), { exitCode: 2 });
  }
  const notes = await fetchProviderReleaseNotes({
    source: options.provider ?? options.source,
    repo: options.repo,
    fromVersion: options.from,
    toVersion: options.to,
    token: options.token ?? process.env.GITHUB_TOKEN,
  });
  if (options.format === "markdown" || options.format === "md") {
    for (const release of notes.releases) {
      io.stdout.write(`- ${release.name}${release.url ? ` (${release.url})` : ""}\n`);
    }
    return 0;
  }
  io.stdout.write(`${JSON.stringify(notes, null, 2)}\n`);
  return 0;
};

const suggestFixesCommand = (options, io) => {
  if (!options.report) {
    throw Object.assign(new Error("suggest-fixes requires --report"), { exitCode: 2 });
  }
  const report = readJSON(path.resolve(io.cwd, String(options.report)));
  const patches = suggestFixes({
    report,
    rulepackPaths: optionArray(options.rulepack).map((file) => path.resolve(io.cwd, String(file))),
    hclRoot: path.resolve(io.cwd, String(options.hclRoot ?? ".")),
  });
  const diff = renderUnifiedDiff(patches);
  if (options.out) {
    writePatchFile(path.resolve(io.cwd, String(options.out)), patches);
  } else {
    io.stdout.write(diff);
  }
  return patches.length > 0 ? 1 : 0;
};

const applyPatchCommand = (options, io) => {
  const patchFile = options._[0] ?? options.patch;
  if (!patchFile) {
    throw Object.assign(new Error("apply-patch requires a patch file"), { exitCode: 2 });
  }
  const result = runCommand("git", ["apply", String(patchFile)], {
    cwd: io.cwd,
    allowFailure: true,
  });
  if (!result.ok) {
    io.stderr.write(result.stderr);
    return 4;
  }
  return 0;
};

const artifactPathsFromOptions = (options, workspace) => {
  const result = {};

  if (options.basePlanJson || options.oldSchemaJson || options.oldSchema) {
    result.base = {
      planJsonPath: options.basePlanJson ? path.resolve(String(options.basePlanJson)) : undefined,
      schemaJsonPath: options.oldSchemaJson || options.oldSchema
        ? path.resolve(String(options.oldSchemaJson ?? options.oldSchema))
        : undefined,
    };
  }
  if (options.headPlanJson || options.newSchemaJson || options.newSchema) {
    result.head = {
      planJsonPath: options.headPlanJson ? path.resolve(String(options.headPlanJson)) : undefined,
      schemaJsonPath: options.newSchemaJson || options.newSchema
        ? path.resolve(String(options.newSchemaJson ?? options.newSchema))
        : undefined,
    };
  }

  if (options.artifactDir) {
    const artifactDir = path.resolve(String(options.artifactDir));
    result.base = {
      ...(result.base ?? {}),
      planJsonPath: path.join(artifactDir, "base", workspace.id, "tfplan.json"),
      schemaJsonPath: path.join(artifactDir, "base", workspace.id, "providers.schema.json"),
    };
    result.head = {
      ...(result.head ?? {}),
      planJsonPath: path.join(artifactDir, "head", workspace.id, "tfplan.json"),
      schemaJsonPath: path.join(artifactDir, "head", workspace.id, "providers.schema.json"),
    };
  }

  return result;
};

const writeReportOutputs = (report, options, config, outDir) => {
  const formats = optionList(options.format, ["json", "markdown"]);
  if (formats.includes("json")) writeJSON(path.join(outDir, "report.json"), report);
  if (formats.includes("markdown") || formats.includes("md")) {
    writeText(path.join(outDir, "report.md"), renderMarkdown(report, config.report?.markdown));
  }
  if (formats.includes("sarif")) {
    writeJSON(path.join(outDir, "report.sarif"), renderSARIF(report));
  }
};

const emitReport = (report, options, io) => {
  const format = options.format ?? "json";
  if (format === "markdown" || format === "md") {
    io.stdout.write(renderMarkdown(report));
    return;
  }
  if (format === "sarif") {
    io.stdout.write(`${JSON.stringify(renderSARIF(report), null, 2)}\n`);
    return;
  }
  io.stdout.write(`${JSON.stringify(report, null, 2)}\n`);
};

const safeParseHCLRoot = (root, limitations) => {
  try {
    return parseHCLRoot(root);
  } catch (error) {
    limitations.push(`${root}: HCL reference analysis failed: ${error.message}`);
    return null;
  }
};

const dedupe = (items) => [...new Set(items.filter(Boolean))];

const ignoredTagPaths = (workspace) => {
  const keys = workspace.allowed_update_noise?.tag_keys ?? [];
  return keys.flatMap((key) => [`tags.${key}`, `tags_all.${key}`]);
};

const autoLocalModuleImpacts = ({ cwd, baseRef, headRef, candidates, workspaces }) => {
  const impacts = [];
  const tempRoot = fs.mkdtempSync(path.join(os.tmpdir(), "terraforetell-module-diff-"));
  const workspacesById = new Map(workspaces.map((workspace) => [workspace.id, workspace]));

  for (const candidate of candidates) {
    if (candidate.kind !== "module" || !candidate.localPath) continue;
    const workspace = workspacesById.get(candidate.workspace) ?? workspaces[0];
    const oldRoot = materializePathAtRef(
      cwd,
      baseRef,
      candidate.localPath,
      path.join(tempRoot, candidate.id, "base"),
    );
    const newRoot = materializePathAtRef(
      cwd,
      headRef,
      candidate.localPath,
      path.join(tempRoot, candidate.id, "head"),
    );
    const result = diffModuleApi({
      oldRoot,
      newRoot,
      consumerRoot: workspace?.absolutePath,
      source: candidate.source,
      fromVersion: candidate.fromVersion,
      toVersion: candidate.toVersion,
      moduleCall: candidate.moduleCall,
      workspaceId: workspace?.id,
      workspaceCriticality: workspace?.criticality,
    });
    impacts.push(
      ...result.changes.map((impact) => ({
        ...impact,
        candidate_ids: [candidate.id],
      })),
    );
  }

  return impacts;
};

const helpText = () => `TerraForetell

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
  --plan-mode hcl-only|schema-only|full   Default: hcl-only. full runs terraform in git worktrees.
  --base-plan-json FILE --head-plan-json FILE
  --old-schema-json FILE --new-schema-json FILE
  --artifact-dir DIR                     Looks for base/<workspace>/tfplan.json and providers.schema.json.
  --format json,markdown,sarif
`;
