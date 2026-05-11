import { actionSeverity, calculateRiskScore, severityRank } from "./domain.js";
import {
  changedPaths,
  redactSensitive,
  sensitivePaths,
  stableHash,
  unknownPaths,
} from "./redact.js";

export const normalizePlan = (plan, options = {}) => {
  const resources = (plan.resource_changes ?? []).map((resourceChange) => {
    const change = resourceChange.change ?? {};
    const before = redactSensitive(
      change.before,
      change.before_sensitive,
      undefined,
      options.sensitivePatterns ?? [],
    );
    const after = redactSensitive(
      change.after,
      change.after_sensitive,
      change.after_unknown,
      options.sensitivePatterns ?? [],
    );

    return {
      address: resourceChange.address,
      previous_address: resourceChange.previous_address ?? null,
      module_address: resourceChange.module_address ?? null,
      mode: resourceChange.mode,
      type: resourceChange.type,
      provider_name: resourceChange.provider_name,
      actions: change.actions ?? ["no-op"],
      action_reason: resourceChange.action_reason ?? change.action_reason ?? null,
      replace_paths: change.replace_paths ?? [],
      before_hash: stableHash(before),
      after_hash: stableHash(after),
      changed_attributes: changedPaths(before, after, {
        ignorePaths: options.ignorePaths ?? [],
      }),
      sensitive_paths: [
        ...sensitivePaths(change.before_sensitive),
        ...sensitivePaths(change.after_sensitive),
      ],
      unknown_paths: unknownPaths(change.after_unknown),
    };
  });

  return {
    workspace_id: options.workspaceId ?? "unknown",
    terraform_version: plan.terraform_version,
    format_version: plan.format_version,
    applyable: plan.applyable ?? null,
    complete: plan.complete ?? null,
    errored: Boolean(plan.errored),
    resources,
    outputs: plan.output_changes ?? {},
    diagnostics: plan.diagnostics ?? [],
  };
};

export const comparePlans = (baselinePlan, targetPlan, context = {}) => {
  if (!targetPlan) return [];

  const impacts = [];
  if (targetPlan.errored) {
    impacts.push({
      workspace_id: context.workspaceId,
      kind: "target_plan_failed",
      severity: "high",
      confidence: "high",
      message: "Target Terraform plan failed; upgrade impact is blocking until diagnostics are resolved.",
      evidence: (targetPlan.diagnostics ?? []).map((diagnostic) => ({
        type: "terraform_plan_diagnostic",
        detail: diagnostic.summary ?? diagnostic.detail ?? String(diagnostic),
      })),
      recommended_actions: [
        "Target diagnostics を確認する",
        "provider schema 変更または module API 変更と HCL 参照を照合する",
      ],
    });
    return impacts;
  }

  const baselineByAddress = new Map(
    (baselinePlan?.resources ?? []).map((resource) => [resource.address, resource]),
  );

  for (const target of targetPlan.resources ?? []) {
    const targetKind = actionKind(target.actions);
    if (targetKind === "no-op") continue;

    const baseline = baselineByAddress.get(target.address);
    const baselineKind = actionKind(baseline?.actions ?? ["no-op"]);
    const targetSeverity = actionKindRank(targetKind);
    const baselineSeverity = actionKindRank(baselineKind);
    const sameAsBaseline =
      baseline &&
      targetKind === baselineKind &&
      JSON.stringify(target.replace_paths) === JSON.stringify(baseline.replace_paths);

    if (sameAsBaseline || targetSeverity <= baselineSeverity) continue;

    const severity = actionSeverity(targetKind, context.workspaceCriticality);
    impacts.push({
      workspace_id: context.workspaceId,
      candidate_ids: context.candidateIds ?? [],
      kind: `plan_${targetKind}`,
      severity,
      confidence: "high",
      resource_address: target.address,
      resource_type: target.type,
      actions_before: baseline?.actions ?? ["no-op"],
      actions_after: target.actions,
      replace_paths: target.replace_paths,
      changed_attributes: target.changed_attributes,
      risk_score: calculateRiskScore({
        severity,
        confidence: "high",
        workspaceCriticality: context.workspaceCriticality,
      }),
      message: planImpactMessage(target, targetKind),
      evidence: [
        {
          type: "terraform_plan_json",
          path: `resource_changes[address=${target.address}].change.actions`,
        },
      ],
      recommended_actions: recommendedPlanActions(targetKind, target),
    });
  }

  return impacts;
};

export const actionKind = (actions) => {
  const value = new Set(actions ?? []);
  if (value.has("delete") && value.has("create")) return "replace";
  if (value.has("delete")) return "delete";
  if (value.has("update")) return "update";
  if (value.has("create")) return "create";
  if (value.has("read")) return "read";
  return "no-op";
};

const actionKindRank = (kind) =>
  ({
    "no-op": 0,
    read: 1,
    create: 2,
    update: 3,
    delete: 4,
    replace: 5,
  })[kind] ?? 0;

const planImpactMessage = (resource, kind) => {
  if (kind === "replace") {
    const paths = resource.replace_paths
      ?.map((path) => path.join("."))
      .filter(Boolean)
      .join(", ");
    return `${resource.address} is planned for replacement${paths ? ` because of ${paths}` : ""}.`;
  }
  return `${resource.address} has a new ${kind} action in the target plan.`;
};

const recommendedPlanActions = (kind, resource) => {
  if (kind === "replace" || kind === "delete") {
    return [
      "destructive action が許可されているか確認する",
      "replace_paths と provider migration guide を照合する",
      "必要なら provider/module version pin の一時差し戻しを検討する",
    ];
  }
  if ((resource.changed_attributes ?? []).some((attribute) => attribute === "tags")) {
    return ["tag-only update かどうか確認する", "allowed_update_noise 設定でノイズ除外できるか確認する"];
  }
  return ["差分属性が provider upgrade 由来か HCL 変更由来か確認する"];
};

export const highestSeverity = (impacts) =>
  impacts.reduce(
    (highest, impact) =>
      severityRank[impact.severity] > severityRank[highest] ? impact.severity : highest,
    "info",
  );
