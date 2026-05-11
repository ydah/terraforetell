import fs from "node:fs";
import path from "node:path";

export const fileExists = (filePath) => {
  try {
    return fs.statSync(filePath).isFile();
  } catch {
    return false;
  }
};

export const directoryExists = (directoryPath) => {
  try {
    return fs.statSync(directoryPath).isDirectory();
  } catch {
    return false;
  }
};

export const ensureDir = (directoryPath) => {
  fs.mkdirSync(directoryPath, { recursive: true });
};

export const readText = (filePath) => fs.readFileSync(filePath, "utf8");

export const readTextIfExists = (filePath) =>
  fileExists(filePath) ? readText(filePath) : null;

export const readJSON = (filePath) => JSON.parse(readText(filePath));

export const writeText = (filePath, contents) => {
  ensureDir(path.dirname(filePath));
  fs.writeFileSync(filePath, contents);
};

export const writeJSON = (filePath, value) => {
  writeText(`${filePath}`, `${JSON.stringify(value, null, 2)}\n`);
};

export const walkFiles = (root, options = {}) => {
  const results = [];
  const ignoredDirectories = new Set([
    ".git",
    ".terraform",
    "node_modules",
    ...optionSet(options.ignoredDirectories),
  ]);
  const extensions = options.extensions ? new Set(options.extensions) : null;

  const visit = (current) => {
    if (!directoryExists(current)) return;

    for (const entry of fs.readdirSync(current, { withFileTypes: true })) {
      if (entry.isDirectory()) {
        if (ignoredDirectories.has(entry.name)) continue;
        visit(path.join(current, entry.name));
        continue;
      }

      if (!entry.isFile()) continue;

      const fullPath = path.join(current, entry.name);
      if (extensions && !extensions.has(path.extname(entry.name))) continue;
      results.push(fullPath);
    }
  };

  visit(root);
  return results.sort();
};

export const normalizePath = (filePath) => filePath.split(path.sep).join("/");

export const relativePath = (root, filePath) =>
  normalizePath(path.relative(root, filePath) || ".");

export const pathMatchesAny = (relativeFilePath, patterns) =>
  patterns.some((pattern) => globLikeMatch(relativeFilePath, pattern));

const optionSet = (value) => (Array.isArray(value) ? value : []);

const globLikeMatch = (value, pattern) => {
  const escaped = pattern
    .split("**")
    .map((part) =>
      part.replace(/[.+^${}()|[\]\\]/g, "\\$&").replace(/\*/g, "[^/]*"),
    )
    .join(".*");
  return new RegExp(`^${escaped}$`).test(value);
};
