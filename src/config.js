import path from "node:path";
import { fileExists, readText } from "./files.js";

export const defaultConfig = () => ({
  version: 1,
  terraform: {
    binary: "terraform",
    default_args: {
      init: ["-input=false"],
      plan: ["-input=false", "-lock-timeout=60s"],
    },
  },
  workspaces: [],
  ignore_paths: [
    "**/.terraform/**",
    ".terraform/**",
    "**/examples/**",
    "examples/**",
    "**/test/**",
    "test/**",
  ],
  candidate_detection: {
    providers: true,
    modules: true,
    lockfile: true,
    local_modules: true,
  },
  analysis: {
    refresh: true,
    compare_baseline_plan: true,
    schema_diff: true,
    module_api_diff: true,
    hcl_reference_analysis: true,
  },
  redaction: {
    enabled: true,
    additional_sensitive_patterns: ["(?i)password", "(?i)secret", "(?i)token"],
  },
  policy: {
    fail_on: [
      { severity: "critical" },
      { severity: "high", workspace_criticality: "critical" },
    ],
    max_unknown_impacts: 5,
  },
  rulepacks: [],
  report: {
    markdown: {
      max_resources_per_section: 50,
      include_noop_summary: true,
    },
    sarif: {
      enabled: true,
    },
  },
});

export const loadConfig = (cwd, configPath) => {
  const configFile = configPath
    ? path.resolve(cwd, configPath)
    : path.resolve(cwd, ".terraforetell.yaml");

  const base = defaultConfig();
  if (!fileExists(configFile)) return normalizeConfig(base, cwd);

  const raw = readText(configFile);
  const parsed = configFile.endsWith(".json")
    ? JSON.parse(raw)
    : parseSimpleYAML(raw);

  return normalizeConfig(deepMerge(base, parsed), cwd);
};

export const normalizeConfig = (config, cwd) => {
  const normalized = structuredClone(config);

  normalized.workspaces = (normalized.workspaces ?? []).map((workspace) => ({
    id: workspace.id ?? workspace.path ?? "root",
    path: workspace.path ?? ".",
    terraform_version: workspace.terraform_version,
    backend_config: ensureArray(workspace.backend_config),
    var_files: ensureArray(workspace.var_files),
    env: workspace.env ?? {},
    criticality: workspace.criticality ?? "medium",
    owners: ensureArray(workspace.owners),
    allowed_update_noise: workspace.allowed_update_noise ?? {},
  }));

  normalized.cwd = cwd;
  return normalized;
};

export const parseSimpleYAML = (source) => {
  const lines = source
    .split(/\r?\n/)
    .map((line) => ({
      indent: line.match(/^\s*/)[0].length,
      content: stripComment(line).trimEnd(),
    }))
    .filter((line) => line.content.trim() !== "");

  const [value] = parseBlock(lines, 0, 0);
  return value ?? {};
};

const parseBlock = (lines, index, indent) => {
  if (index >= lines.length) return [undefined, index];
  if (lines[index].indent < indent) return [undefined, index];

  if (lines[index].content.trimStart().startsWith("- ")) {
    return parseList(lines, index, lines[index].indent);
  }

  return parseMap(lines, index, indent);
};

const parseList = (lines, index, indent) => {
  const result = [];
  let cursor = index;

  while (cursor < lines.length) {
    const line = lines[cursor];
    if (line.indent !== indent || !line.content.trimStart().startsWith("- ")) {
      break;
    }

    const itemText = line.content.trimStart().slice(2).trim();
    cursor += 1;

    if (itemText === "") {
      const [nested, next] = parseBlock(lines, cursor, indent + 2);
      result.push(nested);
      cursor = next;
      continue;
    }

    if (looksLikePair(itemText)) {
      const item = {};
      applyPair(item, itemText);
      if (cursor < lines.length && lines[cursor].indent > indent) {
        const [nested, next] = parseMap(lines, cursor, indent + 2);
        result.push(deepMerge(item, nested ?? {}));
        cursor = next;
      } else {
        result.push(item);
      }
      continue;
    }

    result.push(parseScalar(itemText));
  }

  return [result, cursor];
};

const parseMap = (lines, index, indent) => {
  const result = {};
  let cursor = index;

  while (cursor < lines.length) {
    const line = lines[cursor];
    if (line.indent < indent) break;
    if (line.indent > indent) break;
    if (line.content.trimStart().startsWith("- ")) break;

    const text = line.content.trim();
    const colon = text.indexOf(":");
    if (colon === -1) {
      cursor += 1;
      continue;
    }

    const key = text.slice(0, colon).trim();
    const rest = text.slice(colon + 1).trim();
    cursor += 1;

    if (rest === "") {
      const [nested, next] = parseBlock(lines, cursor, indent + 2);
      result[key] = nested ?? {};
      cursor = next;
      continue;
    }

    result[key] = parseScalar(rest);
  }

  return [result, cursor];
};

const looksLikePair = (text) => /^[A-Za-z0-9_.-]+\s*:/.test(text);

const applyPair = (target, text) => {
  const colon = text.indexOf(":");
  const key = text.slice(0, colon).trim();
  const value = text.slice(colon + 1).trim();
  target[key] = value === "" ? {} : parseScalar(value);
};

const parseScalar = (text) => {
  if (text === "true") return true;
  if (text === "false") return false;
  if (text === "null" || text === "~") return null;
  if (/^-?\d+(\.\d+)?$/.test(text)) return Number(text);
  if (
    (text.startsWith('"') && text.endsWith('"')) ||
    (text.startsWith("'") && text.endsWith("'"))
  ) {
    return text.slice(1, -1);
  }
  if (text.startsWith("[") && text.endsWith("]")) {
    const inner = text.slice(1, -1).trim();
    if (!inner) return [];
    return inner.split(",").map((item) => parseScalar(item.trim()));
  }
  return text;
};

const stripComment = (line) => {
  let quote = null;
  for (let index = 0; index < line.length; index += 1) {
    const character = line[index];
    if ((character === '"' || character === "'") && line[index - 1] !== "\\") {
      quote = quote === character ? null : quote ?? character;
    }
    if (character === "#" && quote === null) return line.slice(0, index);
  }
  return line;
};

const deepMerge = (left, right) => {
  if (!isObject(left) || !isObject(right)) return right;

  const result = { ...left };
  for (const [key, value] of Object.entries(right)) {
    if (Array.isArray(value)) {
      result[key] = value;
      continue;
    }
    result[key] =
      isObject(value) && isObject(result[key])
        ? deepMerge(result[key], value)
        : value;
  }
  return result;
};

const isObject = (value) =>
  value !== null && typeof value === "object" && !Array.isArray(value);

const ensureArray = (value) => {
  if (value === undefined || value === null) return [];
  return Array.isArray(value) ? value : [value];
};
