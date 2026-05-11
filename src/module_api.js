import path from "node:path";
import { calculateRiskScore } from "./domain.js";
import { buildReferenceIndex, parseHCLRoot } from "./hcl.js";
import { canonicalJSON } from "./redact.js";

export const parseModuleApi = (root, metadata = {}) => {
  const model = parseHCLRoot(root);
  return {
    module: metadata.source ?? path.basename(root),
    version: metadata.version,
    variables: model.variables,
    outputs: model.outputs,
    required_providers: Object.fromEntries(
      Object.entries(model.requiredProviders).map(([name, provider]) => [
        name,
        provider.versionConstraint,
      ]),
    ),
    required_version: model.requiredVersion,
  };
};

export const diffModuleApi = ({
  oldRoot,
  newRoot,
  consumerRoot,
  source,
  fromVersion,
  toVersion,
  moduleCall,
  workspaceId,
  workspaceCriticality,
}) => {
  const oldApi = parseModuleApi(oldRoot, { source, version: fromVersion });
  const newApi = parseModuleApi(newRoot, { source, version: toVersion });
  const consumerReferences = consumerRoot
    ? buildReferenceIndex(parseHCLRoot(consumerRoot)).moduleOutputReferences
    : new Map();
  const changes = [];

  compareVariables({ changes, oldApi, newApi, workspaceId, workspaceCriticality });
  compareOutputs({
    changes,
    oldApi,
    newApi,
    consumerReferences,
    moduleCall,
    workspaceId,
    workspaceCriticality,
  });
  compareProviderRequirements({ changes, oldApi, newApi, workspaceId, workspaceCriticality });

  return {
    oldApi,
    newApi,
    changes,
    semver: semverVerdict({
      source: source ?? oldApi.module,
      fromVersion,
      toVersion,
      changes,
    }),
  };
};

const compareVariables = ({ changes, oldApi, newApi, workspaceId, workspaceCriticality }) => {
  for (const [name, previous] of Object.entries(oldApi.variables)) {
    const next = newApi.variables[name];
    if (!next) {
      changes.push(moduleImpact({
        workspaceId,
        moduleSource: newApi.module,
        fromVersion: oldApi.version,
        toVersion: newApi.version,
        objectKind: "variable",
        name,
        changeType: "removed",
        severity: "medium",
        message: `Input variable ${name} was removed from module API.`,
        sourceLocation: previous,
        workspaceCriticality,
      }));
      continue;
    }

    if (previous.hasDefault && !next.hasDefault) {
      changes.push(moduleImpact({
        workspaceId,
        moduleSource: newApi.module,
        fromVersion: oldApi.version,
        toVersion: newApi.version,
        objectKind: "variable",
        name,
        changeType: "default_removed",
        severity: "high",
        message: `Input variable ${name} no longer has a default value.`,
        sourceLocation: next,
        workspaceCriticality,
      }));
    }

    if (canonicalJSON(previous.type) !== canonicalJSON(next.type)) {
      changes.push(moduleImpact({
        workspaceId,
        moduleSource: newApi.module,
        fromVersion: oldApi.version,
        toVersion: newApi.version,
        objectKind: "variable",
        name,
        changeType: "type_changed",
        severity: "high",
        message: `Input variable ${name} type changed.`,
        sourceLocation: next,
        workspaceCriticality,
      }));
    }

    if (previous.nullable === true && next.nullable === false) {
      changes.push(moduleImpact({
        workspaceId,
        moduleSource: newApi.module,
        fromVersion: oldApi.version,
        toVersion: newApi.version,
        objectKind: "variable",
        name,
        changeType: "nullable_changed",
        severity: "medium",
        message: `Input variable ${name} changed nullable from true to false.`,
        sourceLocation: next,
        workspaceCriticality,
      }));
    }

    if (canonicalJSON(previous.validations) !== canonicalJSON(next.validations)) {
      changes.push(moduleImpact({
        workspaceId,
        moduleSource: newApi.module,
        fromVersion: oldApi.version,
        toVersion: newApi.version,
        objectKind: "variable",
        name,
        changeType: "validation_changed",
        severity: "medium",
        message: `Input variable ${name} validation changed.`,
        sourceLocation: next,
        workspaceCriticality,
      }));
    }
  }

  for (const [name, next] of Object.entries(newApi.variables)) {
    if (oldApi.variables[name]) continue;
    if (!next.required) continue;
    changes.push(moduleImpact({
      workspaceId,
      moduleSource: newApi.module,
      fromVersion: oldApi.version,
      toVersion: newApi.version,
      objectKind: "variable",
      name,
      changeType: "added_required",
      severity: "high",
      message: `Required input variable ${name} was added to module API.`,
      sourceLocation: next,
      workspaceCriticality,
    }));
  }
};

const compareOutputs = ({
  changes,
  oldApi,
  newApi,
  consumerReferences,
  moduleCall,
  workspaceId,
  workspaceCriticality,
}) => {
  const moduleName = moduleCall?.replace(/^module\./, "");

  for (const [name, previous] of Object.entries(oldApi.outputs)) {
    const next = newApi.outputs[name];
    const references = moduleName
      ? consumerReferences.get(`${moduleName}.${name}`) ?? []
      : referencesForAnyModuleOutput(consumerReferences, name);

    if (!next) {
      changes.push(moduleImpact({
        workspaceId,
        moduleSource: newApi.module,
        fromVersion: oldApi.version,
        toVersion: newApi.version,
        objectKind: "output",
        name,
        changeType: "removed",
        severity: references.length > 0 ? "high" : "medium",
        message: `Output ${name} was removed from module API.`,
        sourceLocation: previous,
        consumerReferences: references,
        workspaceCriticality,
      }));
      continue;
    }

    if (previous.sensitive !== next.sensitive) {
      changes.push(moduleImpact({
        workspaceId,
        moduleSource: newApi.module,
        fromVersion: oldApi.version,
        toVersion: newApi.version,
        objectKind: "output",
        name,
        changeType: "sensitive_changed",
        severity: "medium",
        message: `Output ${name} sensitive flag changed.`,
        sourceLocation: next,
        consumerReferences: references,
        workspaceCriticality,
      }));
    }
  }
};

const compareProviderRequirements = ({
  changes,
  oldApi,
  newApi,
  workspaceId,
  workspaceCriticality,
}) => {
  for (const [name, previous] of Object.entries(oldApi.required_providers)) {
    const next = newApi.required_providers[name];
    if (next === undefined || previous === next) continue;
    changes.push(moduleImpact({
      workspaceId,
      moduleSource: newApi.module,
      fromVersion: oldApi.version,
      toVersion: newApi.version,
      objectKind: "required_provider",
      name,
      changeType: "constraint_changed",
      severity: "medium",
      message: `Required provider ${name} constraint changed from ${previous} to ${next}.`,
      workspaceCriticality,
    }));
  }

  if (oldApi.required_version && newApi.required_version && oldApi.required_version !== newApi.required_version) {
    changes.push(moduleImpact({
      workspaceId,
      moduleSource: newApi.module,
      fromVersion: oldApi.version,
      toVersion: newApi.version,
      objectKind: "required_version",
      name: "terraform",
      changeType: "constraint_changed",
      severity: "medium",
      message: `Terraform required_version changed from ${oldApi.required_version} to ${newApi.required_version}.`,
      workspaceCriticality,
    }));
  }
};

const moduleImpact = ({
  workspaceId,
  moduleSource,
  fromVersion,
  toVersion,
  objectKind,
  name,
  changeType,
  severity,
  message,
  sourceLocation,
  consumerReferences = [],
  workspaceCriticality,
}) => ({
  workspace_id: workspaceId,
  kind: "module_api",
  module_source: moduleSource,
  from_version: fromVersion,
  to_version: toVersion,
  object_kind: objectKind,
  name,
  change_type: changeType,
  severity,
  confidence: consumerReferences.length > 0 ? "high" : "medium",
  source_location: sourceLocation
    ? {
        file: sourceLocation.file,
        line: sourceLocation.line,
      }
    : undefined,
  consumer_references: consumerReferences.map((reference) => ({
    file: reference.file,
    line: reference.line,
    reference: reference.reference,
  })),
  risk_score: calculateRiskScore({
    severity,
    confidence: consumerReferences.length > 0 ? "high" : "medium",
    workspaceCriticality,
    affectedResources: Math.max(consumerReferences.length, 1),
  }),
  message,
  recommended_actions: [
    "module changelog と migration guide を確認する",
    "consumer 側の module arguments / output references を更新する",
  ],
});

const referencesForAnyModuleOutput = (references, outputName) => {
  const result = [];
  for (const [key, values] of references.entries()) {
    if (!key.endsWith(`.${outputName}`)) continue;
    result.push(...values);
  }
  return result;
};

const semverVerdict = ({ source, fromVersion, toVersion, changes }) => {
  const breaking = changes.filter((change) => ["critical", "high"].includes(change.severity)).length;
  const declaredJump = semverJumpForVersions(fromVersion, toVersion);
  return {
    module: source,
    from_version: fromVersion,
    to_version: toVersion,
    declared_jump: declaredJump,
    detected_breaking_changes: breaking,
    verdict: breaking > 0 && declaredJump !== "major" ? "SEMVER_VIOLATION" : "OK",
    required_action: breaking > 0 ? "manual_review" : "none",
  };
};

const semverJumpForVersions = (fromVersion, toVersion) => {
  const from = parseInt(String(fromVersion ?? "").split(".")[0], 10);
  const to = parseInt(String(toVersion ?? "").split(".")[0], 10);
  if (!Number.isFinite(from) || !Number.isFinite(to)) return "unknown";
  if (from !== to) return "major";
  return "minor_or_patch";
};
