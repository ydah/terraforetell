import fs from "node:fs";
import path from "node:path";
import { runCommand } from "./command.js";
import { ensureDir, readTextIfExists } from "./files.js";

export const isGitRepository = (cwd) =>
  runCommand("git", ["rev-parse", "--is-inside-work-tree"], {
    cwd,
    allowFailure: true,
  }).ok;

export const gitDiffFiles = (cwd, baseRef, headRef) => {
  if (!isGitRepository(cwd) || !baseRef || !headRef) return [];

  const threeDot = runCommand(
    "git",
    ["diff", "--name-only", "--diff-filter=ACMRT", `${baseRef}...${headRef}`],
    { cwd, allowFailure: true },
  );

  const result = threeDot.ok
    ? threeDot
    : runCommand(
        "git",
        ["diff", "--name-only", "--diff-filter=ACMRT", baseRef, headRef],
        { cwd, allowFailure: true },
      );

  if (!result.ok) return [];
  return result.stdout.split(/\r?\n/).map((line) => line.trim()).filter(Boolean);
};

export const readFileAtRef = (cwd, ref, relativeFile) => {
  if (!ref || ref === "WORKTREE") {
    return readTextIfExists(path.resolve(cwd, relativeFile));
  }

  if (!isGitRepository(cwd)) return readTextIfExists(path.resolve(cwd, relativeFile));

  const result = runCommand("git", ["show", `${ref}:${relativeFile}`], {
    cwd,
    allowFailure: true,
    maxBuffer: 1024 * 1024 * 16,
  });
  return result.ok ? result.stdout : null;
};

export const listFilesAtRef = (cwd, ref, relativeDirectory) => {
  if (!ref || ref === "WORKTREE" || !isGitRepository(cwd)) {
    return listFiles(path.resolve(cwd, relativeDirectory)).map((file) =>
      path.relative(cwd, file).split(path.sep).join("/"),
    );
  }

  const result = runCommand(
    "git",
    ["ls-tree", "-r", "--name-only", ref, "--", relativeDirectory],
    { cwd, allowFailure: true },
  );
  if (!result.ok) return [];

  return result.stdout.split(/\r?\n/).map((line) => line.trim()).filter(Boolean);
};

export const materializePathAtRef = (cwd, ref, relativeDirectory, destination) => {
  ensureDir(destination);
  const files = listFilesAtRef(cwd, ref, relativeDirectory);
  for (const file of files) {
    const relativeToRoot = path.relative(relativeDirectory, file);
    const target = path.join(destination, relativeToRoot);
    ensureDir(path.dirname(target));

    if (!ref || ref === "WORKTREE" || !isGitRepository(cwd)) {
      fs.copyFileSync(path.resolve(cwd, file), target);
      continue;
    }

    const contents = readFileAtRef(cwd, ref, file);
    if (contents !== null) fs.writeFileSync(target, contents);
  }
  return destination;
};

export const listTrackedTerraformFiles = (cwd) => {
  if (isGitRepository(cwd)) {
    const result = runCommand("git", ["ls-files"], { cwd, allowFailure: true });
    if (result.ok) {
      return result.stdout
        .split(/\r?\n/)
        .filter((file) => isTerraformRelatedFile(file));
    }
  }

  return listFiles(cwd)
    .map((file) => path.relative(cwd, file).split(path.sep).join("/"))
    .filter((file) => isTerraformRelatedFile(file));
};

export const isTerraformRelatedFile = (file) =>
  file.endsWith(".tf") ||
  file.endsWith(".tf.json") ||
  file.endsWith(".terraform.lock.hcl") ||
  file.endsWith(".terraform-version") ||
  file.endsWith(".tofu-version");

const listFiles = (root) => {
  const results = [];
  const visit = (current) => {
    for (const entry of fs.readdirSync(current, { withFileTypes: true })) {
      if (entry.name === ".git" || entry.name === ".terraform" || entry.name === "node_modules") {
        continue;
      }
      const fullPath = path.join(current, entry.name);
      if (entry.isDirectory()) {
        visit(fullPath);
      } else if (entry.isFile()) {
        results.push(fullPath);
      }
    }
  };
  visit(root);
  return results;
};
