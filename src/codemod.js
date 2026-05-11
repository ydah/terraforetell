import path from "node:path";
import { parseSimpleYAML } from "./config.js";
import { extractBlocks } from "./hcl.js";
import { fileExists, readText, writeText } from "./files.js";

export const loadRulepack = (filePath) => {
  const parsed = parseSimpleYAML(readText(filePath));
  return {
    version: parsed.version ?? 1,
    provider: parsed.provider,
    rules: parsed.rules ?? [],
  };
};

export const suggestFixes = ({ report, rulepackPaths, hclRoot }) => {
  const patches = [];
  const rulepacks = rulepackPaths.filter(fileExists).map(loadRulepack);

  for (const impact of report.impacts ?? []) {
    if (impact.kind !== "provider_schema") continue;
    const rule = findRule(rulepacks, impact);
    if (!rule) continue;

    const codemod = rule.codemod ?? {};
    if (!["rename_attribute", "remove_attribute", "set_attribute"].includes(codemod.type)) {
      continue;
    }

    for (const usage of impact.used_by ?? []) {
      const filePath = path.resolve(hclRoot, usage.file);
      if (!fileExists(filePath)) continue;
      const patch = attributePatch({
        type: codemod.type,
        filePath,
        relativeFile: usage.file,
        from: codemod.from ?? impact.attribute_path?.at(-1),
        to: codemod.to,
        value: codemod.value,
        targetAddress: usage.address,
      });
      if (patch) patches.push({ rule_id: rule.id, ...patch });
    }
  }

  return patches;
};

export const renderUnifiedDiff = (patches) => {
  const lines = [];
  for (const patch of patches) {
    lines.push(`diff --git a/${patch.file} b/${patch.file}`);
    lines.push(`--- a/${patch.file}`);
    lines.push(`+++ b/${patch.file}`);
    if (patch.beforeLines && patch.afterLines) {
      lines.push(`@@ -1,${patch.beforeLines.length} +1,${patch.afterLines.length} @@`);
      for (const line of patch.beforeLines) lines.push(`-${line}`);
      for (const line of patch.afterLines) lines.push(`+${line}`);
      continue;
    }
    const beforeCount = patch.before === null ? 0 : 1;
    const afterCount = patch.after === null ? 0 : 1;
    lines.push(`@@ -${patch.line},${beforeCount} +${patch.line},${afterCount} @@`);
    if (patch.before !== null) lines.push(`-${patch.before}`);
    if (patch.after !== null) lines.push(`+${patch.after}`);
  }
  return `${lines.join("\n")}${lines.length > 0 ? "\n" : ""}`;
};

export const writePatchFile = (outPath, patches) => {
  writeText(outPath, renderUnifiedDiff(patches));
};

const findRule = (rulepacks, impact) => {
  for (const rulepack of rulepacks) {
    if (rulepack.provider && rulepack.provider !== impact.provider) continue;
    const rule = rulepack.rules.find((candidate) => {
      if (candidate.resource_type && candidate.resource_type !== impact.resource_type) return false;
      if (candidate.change_type && candidate.change_type !== impact.change_type) return false;
      const matchAttribute = candidate.match?.attribute_exists;
      if (matchAttribute && matchAttribute !== impact.attribute_path?.at(-1)) return false;
      return true;
    });
    if (rule) return rule;
  }
  return null;
};

const attributePatch = ({ type, filePath, relativeFile, from, to, value, targetAddress }) => {
  if (filePath.endsWith(".tf.json")) {
    return terraformJSONAttributePatch({
      type,
      filePath,
      relativeFile,
      from,
      to,
      value,
      targetAddress,
    });
  }
  return hclAttributePatch({ type, filePath, relativeFile, from, to, value, targetAddress });
};

const hclAttributePatch = ({ type, filePath, relativeFile, from, to, value, targetAddress }) => {
  if (!from && type !== "set_attribute") return null;
  if (type === "rename_attribute" && !to) return null;
  if (type === "set_attribute" && (!to || value === undefined)) return null;

  const source = readText(filePath);
  const targetBlock = findTargetBlock(source, targetAddress);
  if (!targetBlock) return null;
  const lines = readText(filePath).split(/\r?\n/);
  const startLine = source.slice(0, targetBlock.open + 1).split(/\r?\n/).length;
  const endLine = source.slice(0, targetBlock.close).split(/\r?\n/).length;

  if (type === "set_attribute") {
    const indent = indentationForBlock(lines, startLine);
    return {
      file: relativeFile,
      line: startLine + 1,
      before: null,
      after: `${indent}${to} = ${formatHCLValue(value)}`,
    };
  }

  for (let index = startLine; index < endLine; index += 1) {
    const line = lines[index];
    const pattern = new RegExp(`^(\\s*)${escapeRegExp(from)}(\\s*=.*)$`);
    const match = line.match(pattern);
    if (!match) continue;

    if (type === "remove_attribute") {
      return {
        file: relativeFile,
        line: index + 1,
        before: line,
        after: null,
      };
    }

    return {
      file: relativeFile,
      line: index + 1,
      before: line,
      after: `${match[1]}${to}${match[2]}`,
    };
  }
  return null;
};

const terraformJSONAttributePatch = ({
  type,
  filePath,
  relativeFile,
  from,
  to,
  value,
  targetAddress,
}) => {
  const before = readText(filePath);
  const document = JSON.parse(before);
  const target = findTerraformJSONTarget(document, targetAddress);
  if (!target) return null;

  if (type === "rename_attribute") {
    if (!from || !to || target[from] === undefined) return null;
    target[to] = target[from];
    delete target[from];
  }

  if (type === "remove_attribute") {
    if (!from || target[from] === undefined) return null;
    delete target[from];
  }

  if (type === "set_attribute") {
    if (!to || value === undefined) return null;
    target[to] = value;
  }

  const after = `${JSON.stringify(document, null, 2)}\n`;
  if (before === after) return null;

  return {
    file: relativeFile,
    beforeLines: before.replace(/\n$/, "").split(/\r?\n/),
    afterLines: after.replace(/\n$/, "").split(/\r?\n/),
  };
};

const findTargetBlock = (source, targetAddress) => {
  const blocks = extractBlocks(source).filter(
    (block) => block.type === "resource" || block.type === "data",
  );
  if (!targetAddress) return blocks[0];

  return blocks.find((block) => {
    if (block.type === "resource") {
      return `${block.labels[0]}.${block.labels[1]}` === targetAddress;
    }
    return `data.${block.labels[0]}.${block.labels[1]}` === targetAddress;
  });
};

const findTerraformJSONTarget = (document, targetAddress) => {
  if (!targetAddress) return firstTerraformJSONObject(document);
  const parts = targetAddress.split(".");

  if (parts[0] === "data" && parts.length >= 3) {
    return document.data?.[parts[1]]?.[parts[2]];
  }

  if (parts.length >= 2) {
    return document.resource?.[parts[0]]?.[parts[1]];
  }

  return null;
};

const firstTerraformJSONObject = (document) => {
  const resourceType = Object.keys(document.resource ?? {})[0];
  const resourceName = resourceType ? Object.keys(document.resource[resourceType] ?? {})[0] : undefined;
  if (resourceType && resourceName) return document.resource[resourceType][resourceName];
  const dataType = Object.keys(document.data ?? {})[0];
  const dataName = dataType ? Object.keys(document.data[dataType] ?? {})[0] : undefined;
  if (dataType && dataName) return document.data[dataType][dataName];
  return null;
};

const indentationForBlock = (lines, startLine) => {
  const sample = lines.slice(startLine, startLine + 5).find((line) => /^\s+\S/.test(line));
  return sample?.match(/^\s*/)?.[0] ?? "  ";
};

const formatHCLValue = (value) => {
  if (typeof value === "number" || typeof value === "boolean") return String(value);
  if (value === null) return "null";
  return JSON.stringify(String(value));
};

const escapeRegExp = (value) => value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
