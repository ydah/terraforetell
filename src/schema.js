import { calculateRiskScore } from "./domain.js";
import { buildReferenceIndex } from "./hcl.js";
import { canonicalJSON } from "./redact.js";

export const diffProviderSchemas = (oldSchema, newSchema, hclModel, context = {}) => {
  const impacts = [];
  const references = hclModel ? buildReferenceIndex(hclModel) : null;
  const oldProviders = oldSchema.provider_schemas ?? {};
  const newProviders = newSchema.provider_schemas ?? {};

  for (const [provider, oldProvider] of Object.entries(oldProviders)) {
    const newProvider = newProviders[provider];
    if (!newProvider) {
      impacts.push(schemaImpact({
        provider,
        typeKind: "provider",
        typeName: provider,
        changeType: "type_removed",
        severity: "critical",
        message: `${provider} provider schema is missing in target schema.`,
        context,
      }));
      continue;
    }

    compareTypeGroup({
      impacts,
      provider,
      typeKind: "resource",
      oldTypes: oldProvider.resource_schemas ?? {},
      newTypes: newProvider.resource_schemas ?? {},
      references: references?.resourcesByType,
      context,
    });

    compareTypeGroup({
      impacts,
      provider,
      typeKind: "data_source",
      oldTypes: oldProvider.data_source_schemas ?? {},
      newTypes: newProvider.data_source_schemas ?? {},
      references: references?.dataSourcesByType,
      context,
    });
  }

  return impacts;
};

const compareTypeGroup = ({
  impacts,
  provider,
  typeKind,
  oldTypes,
  newTypes,
  references,
  context,
}) => {
  for (const [typeName, oldType] of Object.entries(oldTypes)) {
    const newType = newTypes[typeName];
    const usedBy = references?.get(typeName) ?? [];

    if (!newType) {
      impacts.push(schemaImpact({
        provider,
        typeKind,
        typeName,
        changeType: "type_removed",
        severity: typeKind === "resource" ? "critical" : "high",
        usedBy,
        message: `${typeKind} ${typeName} is missing in target provider schema.`,
        context,
      }));
      continue;
    }

    compareBlocks({
      impacts,
      provider,
      typeKind,
      typeName,
      path: [],
      oldBlock: oldType.block ?? {},
      newBlock: newType.block ?? {},
      usedBy,
      context,
    });

    if (oldType.version !== undefined && newType.version !== undefined && oldType.version !== newType.version) {
      impacts.push(schemaImpact({
        provider,
        typeKind,
        typeName,
        path: ["schema_version"],
        changeType: "schema_version_changed",
        oldValue: oldType.version,
        newValue: newType.version,
        severity: "info",
        usedBy,
        message: `${typeName} schema version changed from ${oldType.version} to ${newType.version}.`,
        context,
      }));
    }
  }
};

const compareBlocks = ({
  impacts,
  provider,
  typeKind,
  typeName,
  path,
  oldBlock,
  newBlock,
  usedBy,
  context,
}) => {
  const oldAttributes = oldBlock.attributes ?? {};
  const newAttributes = newBlock.attributes ?? {};

  for (const [name, oldAttribute] of Object.entries(oldAttributes)) {
    const nextPath = [...path, name];
    const newAttribute = newAttributes[name];
    const attrUsedBy = filterUsedByAttribute(usedBy, name);
    if (!newAttribute) {
      impacts.push(schemaImpact({
        provider,
        typeKind,
        typeName,
        path: nextPath,
        changeType: "attribute_removed",
        oldValue: oldAttribute,
        severity: "high",
        usedBy: attrUsedBy,
        message: `${typeName}.${nextPath.join(".")} is missing in target provider schema.`,
        context,
      }));
      continue;
    }

    if (canonicalJSON(oldAttribute.type) !== canonicalJSON(newAttribute.type)) {
      impacts.push(schemaImpact({
        provider,
        typeKind,
        typeName,
        path: nextPath,
        changeType: "attribute_type_changed",
        oldValue: oldAttribute.type,
        newValue: newAttribute.type,
        severity: attrUsedBy.length > 0 ? "high" : "medium",
        usedBy: attrUsedBy,
        message: `${typeName}.${nextPath.join(".")} type changed.`,
        context,
      }));
    }

    for (const flag of ["required", "computed", "sensitive"]) {
      if (Boolean(oldAttribute[flag]) === Boolean(newAttribute[flag])) continue;
      impacts.push(schemaImpact({
        provider,
        typeKind,
        typeName,
        path: nextPath,
        changeType: `${flag}_changed`,
        oldValue: Boolean(oldAttribute[flag]),
        newValue: Boolean(newAttribute[flag]),
        severity: flag === "required" ? "high" : "medium",
        usedBy: attrUsedBy,
        message: `${typeName}.${nextPath.join(".")} ${flag} flag changed.`,
        context,
      }));
    }
  }

  for (const [name, newAttribute] of Object.entries(newAttributes)) {
    if (oldAttributes[name]) continue;
    if (!newAttribute.required) continue;
    impacts.push(schemaImpact({
      provider,
      typeKind,
      typeName,
      path: [...path, name],
      changeType: "required_attribute_added",
      newValue: newAttribute,
      severity: "high",
      usedBy: filterUsedByAttribute(usedBy, name),
      message: `${typeName}.${[...path, name].join(".")} is newly required.`,
      context,
    }));
  }

  compareNestedBlocks({
    impacts,
    provider,
    typeKind,
    typeName,
    path,
    oldBlocks: oldBlock.block_types ?? {},
    newBlocks: newBlock.block_types ?? {},
    usedBy,
    context,
  });
};

const compareNestedBlocks = ({
  impacts,
  provider,
  typeKind,
  typeName,
  path,
  oldBlocks,
  newBlocks,
  usedBy,
  context,
}) => {
  for (const [name, oldNested] of Object.entries(oldBlocks)) {
    const nextPath = [...path, name];
    const newNested = newBlocks[name];
    if (!newNested) {
      impacts.push(schemaImpact({
        provider,
        typeKind,
        typeName,
        path: nextPath,
        changeType: "nested_block_removed",
        severity: "high",
        usedBy,
        message: `${typeName}.${nextPath.join(".")} nested block was removed.`,
        context,
      }));
      continue;
    }

    if (oldNested.nesting_mode !== newNested.nesting_mode) {
      impacts.push(schemaImpact({
        provider,
        typeKind,
        typeName,
        path: nextPath,
        changeType: "nesting_mode_changed",
        oldValue: oldNested.nesting_mode,
        newValue: newNested.nesting_mode,
        severity: "high",
        usedBy,
        message: `${typeName}.${nextPath.join(".")} nesting mode changed.`,
        context,
      }));
    }

    compareBlocks({
      impacts,
      provider,
      typeKind,
      typeName,
      path: nextPath,
      oldBlock: oldNested.block ?? {},
      newBlock: newNested.block ?? {},
      usedBy,
      context,
    });
  }
};

const schemaImpact = ({
  provider,
  typeKind,
  typeName,
  path = [],
  changeType,
  oldValue,
  newValue,
  severity,
  usedBy = [],
  message,
  context,
}) => ({
  workspace_id: context.workspaceId,
  candidate_ids: context.candidateIds ?? [],
  kind: "provider_schema",
  provider,
  type_kind: typeKind,
  resource_type: typeKind === "resource" ? typeName : undefined,
  data_source_type: typeKind === "data_source" ? typeName : undefined,
  change_type: changeType,
  attribute_path: path,
  severity,
  confidence: usedBy.length > 0 ? "high" : "medium",
  used_by: usedBy.map((usage) => ({
    address: usage.address,
    file: usage.file,
    line: usage.attributeLines?.[path[0]] ?? usage.line,
  })),
  old_value: summarizeValue(oldValue),
  new_value: summarizeValue(newValue),
  risk_score: calculateRiskScore({
    severity,
    confidence: usedBy.length > 0 ? "high" : "medium",
    workspaceCriticality: context.workspaceCriticality,
    affectedResources: Math.max(usedBy.length, 1),
  }),
  message,
  evidence: [
    {
      type: "terraform_provider_schema_json",
      path: path.length > 0 ? path.join(".") : typeName,
    },
  ],
  recommended_actions: [
    "provider migration guide を確認する",
    "HCL の参照箇所と target plan diagnostics を照合する",
  ],
});

const filterUsedByAttribute = (usedBy, attributeName) =>
  (usedBy ?? []).filter((usage) => usage.attributes?.includes(attributeName));

const summarizeValue = (value) => {
  if (value === undefined) return undefined;
  const text = canonicalJSON(value);
  return text.length > 200 ? `${text.slice(0, 197)}...` : JSON.parse(text);
};
