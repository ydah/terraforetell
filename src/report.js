import { severityRank } from "./domain.js";

export const createReport = ({
  baseRef,
  headRef,
  candidates = [],
  workspaces = [],
  impacts = [],
  suggestedPatches = [],
  releaseNotes = [],
  limitations = [],
}) => {
  const normalizedImpacts = impacts.map((impact, index) => ({
    id: impact.id ?? `impact-${String(index + 1).padStart(3, "0")}`,
    ...impact,
  }));

  return {
    schema_version: "1.0",
    generated_at: new Date().toISOString(),
    base_ref: baseRef,
    head_ref: headRef,
    summary: summarize({ candidates, workspaces, impacts: normalizedImpacts }),
    candidates,
    workspaces: workspaces.map((workspace) => ({
      id: workspace.id,
      path: workspace.path,
      criticality: workspace.criticality,
      owners: workspace.owners ?? [],
      inferred: Boolean(workspace.inferred),
    })),
    impacts: normalizedImpacts,
    suggested_patches: suggestedPatches,
    release_notes: releaseNotes,
    limitations,
  };
};

export const summarize = ({ candidates, workspaces, impacts }) => {
  const summary = {
    workspaces_analyzed: workspaces.length,
    candidates: candidates.length,
    blocking_impacts: impacts.filter((impact) => ["critical", "high"].includes(impact.severity)).length,
    critical: 0,
    high: 0,
    medium: 0,
    low: 0,
    info: 0,
  };

  for (const impact of impacts) {
    if (summary[impact.severity] !== undefined) summary[impact.severity] += 1;
  }

  return summary;
};

export const renderMarkdown = (report, options = {}) => {
  const lines = [];
  const blocked = report.summary.critical > 0 || report.summary.high > 0;
  const maxRows = options.maxResourcesPerSection ?? 50;

  lines.push("## TerraForetell Upgrade Impact Report");
  lines.push("");
  lines.push(`結論: **${blocked ? "BLOCKED" : "PASS"}**`);
  lines.push("");

  if (report.candidates.length > 0) {
    lines.push(`- 対象 upgrade: ${report.candidates.map(formatCandidate).join(", ")}`);
  } else {
    lines.push("- 対象 upgrade: 検出なし");
  }
  lines.push(`- 解析 workspace: ${report.summary.workspaces_analyzed}`);
  lines.push(
    `- blocking impact: ${report.summary.critical} critical, ${report.summary.high} high`,
  );
  lines.push("");

  for (const severity of ["critical", "high", "medium", "low", "info"]) {
    const impacts = report.impacts
      .filter((impact) => impact.severity === severity)
      .sort(compareImpacts)
      .slice(0, maxRows);
    if (impacts.length === 0) continue;

    lines.push(`### ${capitalize(severity)}`);
    lines.push("");
    lines.push("| workspace | target | impact | reason |");
    lines.push("|---|---|---|---|");
    for (const impact of impacts) {
      lines.push(
        `| ${escapePipe(impact.workspace_id ?? "-")} | \`${escapePipe(targetLabel(impact))}\` | ${escapePipe(impact.kind)} | ${escapePipe(impact.message ?? "-")} |`,
      );
    }
    lines.push("");
  }

  if (report.limitations.length > 0) {
    lines.push("### Limitations");
    lines.push("");
    for (const limitation of report.limitations) {
      lines.push(`- ${limitation}`);
    }
    lines.push("");
  }

  if ((report.release_notes ?? []).some((item) => item.releases?.length > 0)) {
    lines.push("### Release Notes");
    lines.push("");
    for (const item of report.release_notes) {
      if (!item.releases?.length) continue;
      lines.push(`#### ${item.provider}`);
      lines.push("");
      for (const release of item.releases) {
        lines.push(`- ${release.name}${release.url ? ` (${release.url})` : ""}`);
      }
      lines.push("");
    }
  }

  const actions = recommendedActions(report.impacts);
  if (actions.length > 0) {
    lines.push("### 確認すべきこと");
    lines.push("");
    actions.forEach((action, index) => {
      lines.push(`${index + 1}. ${action}`);
    });
    lines.push("");
  }

  return `${lines.join("\n").trimEnd()}\n`;
};

export const formatCandidate = (candidate) => {
  const version = candidate.fromVersion || candidate.toVersion
    ? ` ${candidate.fromVersion ?? "?"} -> ${candidate.toVersion ?? "?"}`
    : "";
  return `\`${candidate.source}${version}\``;
};

const targetLabel = (impact) =>
  impact.resource_address ??
  impact.resource_type ??
  impact.data_source_type ??
  impact.module_source ??
  impact.name ??
  impact.provider ??
  impact.kind;

const compareImpacts = (left, right) =>
  (severityRank[right.severity] ?? 0) - (severityRank[left.severity] ?? 0) ||
  String(left.workspace_id ?? "").localeCompare(String(right.workspace_id ?? ""));

const recommendedActions = (impacts) => {
  const actions = [];
  if (impacts.some((impact) => impact.kind === "plan_replace" || impact.kind === "plan_delete")) {
    actions.push("replace/delete 対象 resource が本当に許可されているか確認する。");
  }
  if (impacts.some((impact) => impact.kind === "provider_schema")) {
    actions.push("provider migration guide と HCL 参照箇所を照合する。");
  }
  if (impacts.some((impact) => impact.kind === "module_api")) {
    actions.push("module の variable/output 互換性と consumer 側参照を更新する。");
  }
  return actions;
};

const escapePipe = (value) => String(value).replace(/\|/g, "\\|").replace(/\n/g, " ");

const capitalize = (value) => `${value[0].toUpperCase()}${value.slice(1)}`;
