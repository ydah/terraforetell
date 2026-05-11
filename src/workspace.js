import path from "node:path";
import {
  directoryExists,
  normalizePath,
  pathMatchesAny,
  walkFiles,
} from "./files.js";

export const resolveWorkspaces = (cwd, config, changedFiles = [], selected = []) => {
  const selectedSet = new Set(selected);
  const configured = config.workspaces ?? [];

  if (configured.length > 0) {
    return configured
      .filter((workspace) => selectedSet.size === 0 || selectedSet.has(workspace.id))
      .map((workspace) => ({
        ...workspace,
        absolutePath: path.resolve(cwd, workspace.path),
      }));
  }

  const ignored = config.ignore_paths ?? [];
  const changedDirectories = new Set(
    changedFiles
      .filter((file) => file.endsWith(".tf") || file.endsWith(".tf.json"))
      .map((file) => normalizePath(path.dirname(file))),
  );

  const terraformFiles = walkFiles(cwd).filter((filePath) => {
    const relative = normalizePath(path.relative(cwd, filePath));
    if (!relative.endsWith(".tf") && !relative.endsWith(".tf.json")) return false;
    return !pathMatchesAny(relative, ignored);
  });

  const directories = new Set(
    terraformFiles.map((filePath) => normalizePath(path.relative(cwd, path.dirname(filePath))) || "."),
  );

  const candidates = [...directories].filter((directory) => {
    if (changedDirectories.size === 0) return true;
    return [...changedDirectories].some(
      (changed) =>
        changed === directory ||
        changed.startsWith(`${directory}/`) ||
        directory.startsWith(`${changed}/`),
    );
  });

  const resolved = (candidates.length > 0 ? candidates : ["."])
    .filter((directory) => selectedSet.size === 0 || selectedSet.has(workspaceId(directory)))
    .map((directory) => ({
      id: workspaceId(directory),
      path: directory,
      absolutePath: path.resolve(cwd, directory),
      criticality: "medium",
      backend_config: [],
      var_files: [],
      env: {},
      owners: [],
      inferred: true,
    }))
    .filter((workspace) => directoryExists(workspace.absolutePath));

  return resolved.length > 0
    ? resolved
    : [
        {
          id: "root",
          path: ".",
          absolutePath: cwd,
          criticality: "medium",
          backend_config: [],
          var_files: [],
          env: {},
          owners: [],
          inferred: true,
        },
      ];
};

export const workspaceForFile = (workspaces, file) => {
  const normalized = normalizePath(file);
  const sorted = [...workspaces].sort((a, b) => b.path.length - a.path.length);
  return (
    sorted.find((workspace) => {
      if (workspace.path === ".") return true;
      const workspacePath = normalizePath(workspace.path);
      return normalized === workspacePath || normalized.startsWith(`${workspacePath}/`);
    }) ?? sorted[0]
  );
};

const workspaceId = (directory) => {
  if (!directory || directory === ".") return "root";
  return directory.replace(/[^A-Za-z0-9_.-]+/g, "-").replace(/^-|-$/g, "");
};
