export const shouldBlock = (report, config) => {
  const failOn = config.policy?.fail_on ?? [{ severity: "critical" }];
  const workspaces = new Map(report.workspaces.map((workspace) => [workspace.id, workspace]));

  if (unknownPolicyExceeded(report, config)) return true;

  return report.impacts.some((impact) =>
    failOn.some((rule) => {
      if (rule.severity !== impact.severity) return false;
      if (!rule.workspace_criticality) return true;
      const workspace = workspaces.get(impact.workspace_id);
      return workspace?.criticality === rule.workspace_criticality;
    }),
  );
};

const unknownPolicyExceeded = (report, config) => {
  const maxUnknownImpacts = config.policy?.max_unknown_impacts;
  if (maxUnknownImpacts === undefined) return false;

  return report.impacts.some(
    (impact) =>
      impact.kind === "plan_unknowns" &&
      Number(impact.affected_resources ?? 0) > maxUnknownImpacts,
  );
};
