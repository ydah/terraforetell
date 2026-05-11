export const renderSARIF = (report) => {
  const rules = new Map();
  const results = [];

  for (const impact of report.impacts) {
    const locations = sourceLocationsForImpact(impact);
    if (locations.length === 0) continue;

    const ruleId = [impact.kind, impact.change_type].filter(Boolean).join(".");
    rules.set(ruleId, {
      id: ruleId,
      shortDescription: { text: ruleId },
      fullDescription: { text: impact.message ?? ruleId },
      defaultConfiguration: { level: sarifLevel(impact.severity) },
    });

    for (const location of locations) {
      results.push({
        ruleId,
        level: sarifLevel(impact.severity),
        message: { text: impact.message ?? impact.kind },
        locations: [
          {
            physicalLocation: {
              artifactLocation: { uri: location.file },
              region: { startLine: Math.max(1, location.line ?? 1) },
            },
          },
        ],
      });
    }
  }

  return {
    version: "2.1.0",
    $schema: "https://json.schemastore.org/sarif-2.1.0.json",
    runs: [
      {
        tool: {
          driver: {
            name: "TerraForetell",
            informationUri: "https://github.com/terraforetell/terraforetell",
            rules: [...rules.values()],
          },
        },
        results,
      },
    ],
  };
};

const sourceLocationsForImpact = (impact) => {
  if (impact.used_by?.length) return impact.used_by;
  if (impact.consumer_references?.length) return impact.consumer_references;
  if (impact.source_location) return [impact.source_location];
  return [];
};

const sarifLevel = (severity) => {
  if (severity === "critical" || severity === "high") return "error";
  if (severity === "medium") return "warning";
  return "note";
};
