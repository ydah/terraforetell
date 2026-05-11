import path from "node:path";
import { parseHCLText } from "./hcl.js";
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

const dedupeLocations = (locations) => {
  const seen = new Set();
  return locations.filter((location) => {
    const key = `${location.file}:${location.line}`;
    if (seen.has(key)) return false;
    seen.add(key);
    return true;
  });
};
