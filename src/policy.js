export const shouldBlock = (report, config) => {
  const failOn = config.policy?.fail_on ?? [{ severity: "critical" }];
  const workspaces = new Map(report.workspaces.map((workspace) => [workspace.id, workspace]));

  return report.impacts.some((impact) =>
    failOn.some((rule) => {
      if (rule.severity !== impact.severity) return false;
      if (!rule.workspace_criticality) return true;
      const workspace = workspaces.get(impact.workspace_id);
      return workspace?.criticality === rule.workspace_criticality;
    }),
  );
};
