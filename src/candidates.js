import path from "node:path";
import { parseHCLRoot, parseHCLText } from "./hcl.js";
import { gitDiffFiles, listTrackedTerraformFiles, readFileAtRef } from "./git.js";
import { semverJump, versionFromConstraint } from "./semver.js";
import { workspaceForFile } from "./workspace.js";

export const detectCandidates = ({ cwd, baseRef, headRef, config, workspaces }) => {
  const changedFiles = gitDiffFiles(cwd, baseRef, headRef);
  const files = changedFiles.length > 0 ? changedFiles : listTrackedTerraformFiles(cwd);
  const candidates = new Map();

  for (const file of files) {
    if (!isCandidateSource(file)) continue;

    const oldText = readFileAtRef(cwd, baseRef, file) ?? "";
    const newText = readFileAtRef(cwd, headRef, file) ?? "";
    const workspace = workspaceForFile(workspaces, file);

    if (file.endsWith(".terraform.lock.hcl") && config.candidate_detection.lockfile) {
      addProviderLockCandidates(candidates, oldText, newText, file, workspace);
    }

    if ((file.endsWith(".tf") || file.endsWith(".tf.json")) && config.candidate_detection.providers) {
      addProviderRequirementCandidates(candidates, oldText, newText, file, workspace);
    }

    if ((file.endsWith(".tf") || file.endsWith(".tf.json")) && config.candidate_detection.modules) {
      addModuleCandidates(candidates, oldText, newText, file, workspace);
    }

    if (file.endsWith(".terraform-version") || file.endsWith(".tofu-version")) {
      addTerraformCoreCandidate(candidates, oldText, newText, file, workspace);
    }
  }

  if (changedFiles.length > 0 && config.candidate_detection.local_modules) {
    addLocalModuleContentCandidates(candidates, {
      cwd,
      changedFiles,
      workspaces,
      baseRef,
      headRef,
    });
  }

  return {
    changedFiles: files,
    candidates: [...candidates.values()].map((candidate, index) => ({
      id: candidate.id ?? `cand-${String(index + 1).padStart(3, "0")}`,
      ...candidate,
      affectedWorkspaces: [...candidate.affectedWorkspaces].sort(),
      detectedFrom: dedupeLocations(candidate.detectedFrom),
    })),
  };
};

const addLocalModuleContentCandidates = (
  candidates,
  { cwd, changedFiles, workspaces, baseRef, headRef },
) => {
  for (const workspace of workspaces) {
    const model = safeParseWorkspace(workspace.absolutePath);
    for (const module of model.modules) {
      if (!isLocalSource(module.source)) continue;
      const modulePath = normalizeRelativePath(
        path.relative(cwd, path.resolve(workspace.absolutePath, module.source)),
      );
      const changedModuleFiles = changedFiles.filter(
        (file) =>
          isTerraformModuleFile(file) &&
          (file === modulePath || file.startsWith(`${modulePath}/`)),
      );
      if (changedModuleFiles.length === 0) continue;

      upsertCandidate(candidates, `module-local:${workspace.id}:${module.name}`, {
        kind: "module",
        name: module.name,
        source: module.source,
        moduleCall: module.address,
        fromVersion: baseRef,
        toVersion: headRef,
        semverJump: "unknown",
        workspace: workspace.id,
        localPath: modulePath,
        consumerRoot: workspace.path,
        detectedFrom: changedModuleFiles.map((file) => ({ file, line: 1 })),
        affectedWorkspaces: new Set([workspace.id]),
      });
    }
  }
};

const addProviderLockCandidates = (candidates, oldText, newText, file, workspace) => {
  const oldProviders = parseLockfileProviders(oldText);
  const newProviders = parseLockfileProviders(newText);

  for (const [source, next] of Object.entries(newProviders)) {
    const previous = oldProviders[source];
    if (!previous || previous.version === next.version) continue;
    upsertCandidate(candidates, providerCandidateKey(source), {
      kind: "provider",
      name: source.split("/").at(-1),
      source,
      fromVersion: previous.version,
      toVersion: next.version,
      semverJump: semverJump(previous.version, next.version),
      detectedFrom: [{ file, line: next.line }],
      affectedWorkspaces: new Set([workspace.id]),
    });
  }
};

const addProviderRequirementCandidates = (candidates, oldText, newText, file, workspace) => {
  const oldModel = parseHCLText(oldText, file);
  const newModel = parseHCLText(newText, file);

  for (const [name, next] of Object.entries(newModel.requiredProviders)) {
    const previous = oldModel.requiredProviders[name];
    if (!previous) continue;
    if (
      previous.source === next.source &&
      previous.versionConstraint === next.versionConstraint
    ) {
      continue;
    }

    const source = next.source ?? previous.source;
    const fromVersion = versionFromConstraint(previous.versionConstraint);
    const toVersion = versionFromConstraint(next.versionConstraint);
    upsertCandidate(candidates, providerCandidateKey(source), {
      kind: "provider",
      name,
      source,
      fromVersion,
      toVersion,
      fromConstraint: previous.versionConstraint,
      toConstraint: next.versionConstraint,
      semverJump: semverJump(fromVersion, toVersion),
      detectedFrom: [{ file, line: next.line }],
      affectedWorkspaces: new Set([workspace.id]),
    });
  }
};

const addModuleCandidates = (candidates, oldText, newText, file, workspace) => {
  const oldModules = Object.fromEntries(
    parseHCLText(oldText, file).modules.map((module) => [module.name, module]),
  );
  const newModules = Object.fromEntries(
    parseHCLText(newText, file).modules.map((module) => [module.name, module]),
  );

  for (const [name, next] of Object.entries(newModules)) {
    const previous = oldModules[name];
    if (!previous) continue;
    if (previous.source === next.source && previous.version === next.version && previous.ref === next.ref) {
      continue;
    }

    const fromVersion = previous.version ?? previous.ref;
    const toVersion = next.version ?? next.ref;
    upsertCandidate(candidates, `module:${workspace.id}:${name}`, {
      kind: "module",
      name,
      source: next.source ?? previous.source,
      moduleCall: `module.${name}`,
      fromVersion,
      toVersion,
      semverJump: semverJump(fromVersion, toVersion),
      workspace: workspace.id,
      detectedFrom: [{ file, line: next.line }],
      affectedWorkspaces: new Set([workspace.id]),
    });
  }
};

const addTerraformCoreCandidate = (candidates, oldText, newText, file, workspace) => {
  const previous = oldText.trim();
  const next = newText.trim();
  if (!previous || !next || previous === next) return;
  upsertCandidate(candidates, `terraform_core:${path.basename(file)}`, {
    kind: "terraform_core",
    name: path.basename(file).includes("tofu") ? "opentofu" : "terraform",
    source: path.basename(file),
    fromVersion: previous,
    toVersion: next,
    semverJump: semverJump(previous, next),
    detectedFrom: [{ file, line: 1 }],
    affectedWorkspaces: new Set([workspace.id]),
  });
};

const parseLockfileProviders = (source) => {
  const providers = {};
  const pattern = /provider\s+"([^"]+)"\s*\{([\s\S]*?)\n\}/g;
  for (const match of source.matchAll(pattern)) {
    const version = match[2].match(/\bversion\s*=\s*"([^"]+)"/)?.[1];
    if (!version) continue;
    providers[match[1]] = {
      source: match[1],
      version,
      line: source.slice(0, match.index).split(/\r?\n/).length,
    };
  }
  return providers;
};

const upsertCandidate = (candidates, key, candidate) => {
  const existing = candidates.get(key);
  if (!existing) {
    candidates.set(key, { ...candidate, id: candidate.id ?? key.replace(/[^A-Za-z0-9_-]+/g, "-") });
    return;
  }

  existing.detectedFrom.push(...candidate.detectedFrom);
  for (const workspace of candidate.affectedWorkspaces) {
    existing.affectedWorkspaces.add(workspace);
  }
  if (!existing.fromVersion) existing.fromVersion = candidate.fromVersion;
  if (!existing.toVersion) existing.toVersion = candidate.toVersion;
};

const providerCandidateKey = (source) => `provider:${source}`;

const isCandidateSource = (file) =>
  file.endsWith(".tf") ||
  file.endsWith(".tf.json") ||
  file.endsWith(".terraform.lock.hcl") ||
  file.endsWith(".terraform-version") ||
  file.endsWith(".tofu-version");

const isTerraformModuleFile = (file) => file.endsWith(".tf") || file.endsWith(".tf.json");

const isLocalSource = (source) =>
  source?.startsWith("./") || source?.startsWith("../") || path.isAbsolute(source);

const normalizeRelativePath = (filePath) => filePath.split(path.sep).join("/");

const safeParseWorkspace = (root) => {
  try {
    return parseHCLRoot(root);
  } catch {
    return { modules: [] };
  }
};

const dedupeLocations = (locations) => {
  const seen = new Set();
  return locations.filter((location) => {
    const key = `${location.file}:${location.line}`;
    if (seen.has(key)) return false;
    seen.add(key);
    return true;
  });
};
