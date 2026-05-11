import crypto from "node:crypto";

export const redactSensitive = (value, sensitiveShape, unknownShape, sensitivePatterns = []) =>
  redactWalk(value, sensitiveShape, unknownShape, compilePatterns(sensitivePatterns));

export const sensitivePaths = (shape) => collectTruePaths(shape);

export const unknownPaths = (shape) => collectTruePaths(shape);

export const stableHash = (value) =>
  `sha256:${crypto.createHash("sha256").update(canonicalJSON(value)).digest("hex")}`;

export const canonicalJSON = (value) => {
  if (value === undefined) return JSON.stringify("<undefined>");
  if (value === null || typeof value !== "object") return JSON.stringify(value);
  if (Array.isArray(value)) return `[${value.map((item) => canonicalJSON(item)).join(",")}]`;
  return `{${Object.keys(value)
    .sort()
    .map((key) => `${JSON.stringify(key)}:${canonicalJSON(value[key])}`)
    .join(",")}}`;
};

export const changedPaths = (before, after, options = {}) => {
  const ignored = new Set(options.ignorePaths ?? []);
  const results = [];
  diffWalk(before, after, [], results, ignored);
  return [...new Set(results.map((path) => path[0] ?? "<root>"))].sort();
};

const redactWalk = (value, sensitiveShape, unknownShape, sensitivePatterns, key = "") => {
  if (matchesSensitivePattern(key, sensitivePatterns)) return "<sensitive>";
  if (sensitiveShape === true) return "<sensitive>";
  if (unknownShape === true) return "<unknown>";
  if (value === null || typeof value !== "object") return value;

  if (Array.isArray(value)) {
    return value.map((item, index) =>
      redactWalk(item, sensitiveShape?.[index], unknownShape?.[index], sensitivePatterns, String(index)),
    );
  }

  return Object.fromEntries(
    Object.entries(value).map(([key, child]) => [
      key,
      redactWalk(child, sensitiveShape?.[key], unknownShape?.[key], sensitivePatterns, key),
    ]),
  );
};

const collectTruePaths = (shape, prefix = []) => {
  if (shape === true) return [prefix];
  if (shape === null || typeof shape !== "object") return [];
  return Object.entries(shape).flatMap(([key, value]) =>
    collectTruePaths(value, [...prefix, key]),
  );
};

const diffWalk = (before, after, path, results, ignored) => {
  const joined = path.join(".");
  if (ignored.has(joined)) return;
  if (canonicalJSON(before) === canonicalJSON(after)) return;

  if (
    before === null ||
    after === null ||
    typeof before !== "object" ||
    typeof after !== "object" ||
    Array.isArray(before) !== Array.isArray(after)
  ) {
    results.push(path);
    return;
  }

  const keys = new Set([...Object.keys(before), ...Object.keys(after)]);
  for (const key of keys) {
    diffWalk(before[key], after[key], [...path, key], results, ignored);
  }
};

const compilePatterns = (patterns) =>
  patterns.map((pattern) => {
    const source = String(pattern);
    if (source.startsWith("(?i)")) return new RegExp(source.slice(4), "i");
    return new RegExp(source);
  });

const matchesSensitivePattern = (key, patterns) =>
  key && patterns.some((pattern) => pattern.test(key));
