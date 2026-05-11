import path from "node:path";
import { parseSimpleYAML } from "./config.js";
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
    if (codemod.type !== "rename_attribute") continue;

    for (const usage of impact.used_by ?? []) {
      const filePath = path.resolve(hclRoot, usage.file);
      if (!fileExists(filePath)) continue;
      const patch = renameAttributePatch({
        filePath,
        relativeFile: usage.file,
        from: codemod.from ?? impact.attribute_path?.at(-1),
        to: codemod.to,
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
    lines.push(`@@ -${patch.line},1 +${patch.line},1 @@`);
    lines.push(`-${patch.before}`);
    lines.push(`+${patch.after}`);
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

const renameAttributePatch = ({ filePath, relativeFile, from, to }) => {
  if (!from || !to) return null;
  const lines = readText(filePath).split(/\r?\n/);
  for (let index = 0; index < lines.length; index += 1) {
    const line = lines[index];
    const pattern = new RegExp(`^(\\s*)${escapeRegExp(from)}(\\s*=.*)$`);
    const match = line.match(pattern);
    if (!match) continue;
    return {
      file: relativeFile,
      line: index + 1,
      before: line,
      after: `${match[1]}${to}${match[2]}`,
    };
  }
  return null;
};

const escapeRegExp = (value) => value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
