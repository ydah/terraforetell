export const severityWeight = {
  critical: 100,
  high: 60,
  medium: 30,
  low: 10,
  info: 1,
};

export const confidenceWeight = {
  high: 1,
  medium: 0.75,
  low: 0.4,
};

export const criticalityWeight = {
  critical: 2,
  high: 1.5,
  medium: 1,
  low: 0.5,
};

export const severityRank = {
  info: 0,
  low: 1,
  medium: 2,
  high: 3,
  critical: 4,
};

export const actionSeverity = (actionKind, workspaceCriticality = "medium") => {
  if (actionKind === "replace" || actionKind === "delete") {
    return workspaceCriticality === "critical" ? "critical" : "high";
  }
  if (actionKind === "update") return "medium";
  if (actionKind === "create" || actionKind === "read") return "low";
  return "info";
};

export const calculateRiskScore = ({
  severity,
  confidence,
  workspaceCriticality,
  affectedResources = 1,
}) => {
  const blastRadiusWeight = Math.min(
    3,
    Math.log10(Math.max(affectedResources, 0) + 1) + 1,
  );

  return Math.round(
    (severityWeight[severity] ?? 1) *
      (criticalityWeight[workspaceCriticality] ?? 1) *
      (confidenceWeight[confidence] ?? 0.75) *
      blastRadiusWeight,
  );
};

export const maxSeverity = (left, right) =>
  severityRank[left] >= severityRank[right] ? left : right;
