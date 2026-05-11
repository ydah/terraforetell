import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { runCommand } from "./command.js";
import { ensureDir, writeText } from "./files.js";
import { isGitRepository } from "./git.js";

export const runTerraformAnalysis = ({ cwd, config, baseRef, headRef, workspaces, outDir }) => {
  if (!isGitRepository(cwd)) {
    return {
      artifacts: new Map(),
      diagnostics: ["Terraform runner skipped: base/head checkout requires a git repository."],
    };
  }

  const tempRoot = fs.mkdtempSync(path.join(os.tmpdir(), "terraforetell-"));
  const diagnostics = [];
  const artifacts = new Map();

  const checkouts = {
    base: checkoutRef({ cwd, tempRoot, ref: baseRef, label: "base", diagnostics }),
    head: checkoutRef({ cwd, tempRoot, ref: headRef, label: "head", diagnostics }),
  };

  for (const workspace of workspaces) {
    const workspaceArtifacts = {};
    for (const label of ["base", "head"]) {
      const checkout = checkouts[label];
      if (!checkout) continue;

      const result = runWorkspace({
        root: checkout.path,
        workspace,
        label,
        config,
        outDir,
      });
      workspaceArtifacts[label] = result;
      diagnostics.push(...result.diagnostics);
    }
    artifacts.set(workspace.id, workspaceArtifacts);
  }

  for (const checkout of Object.values(checkouts)) {
    if (!checkout?.worktree) continue;
    runCommand("git", ["worktree", "remove", "--force", checkout.path], {
      cwd,
      allowFailure: true,
    });
  }

  return { artifacts, diagnostics };
};

const checkoutRef = ({ cwd, tempRoot, ref, label, diagnostics }) => {
  if (!ref || ref === "WORKTREE") return { path: cwd, worktree: false };
  const destination = path.join(tempRoot, label);
  const result = runCommand("git", ["worktree", "add", "--detach", destination, ref], {
    cwd,
    allowFailure: true,
  });
  if (!result.ok) {
    diagnostics.push(`Terraform runner checkout failed for ${label} ${ref}: ${result.stderr.trim()}`);
    return null;
  }
  return { path: destination, worktree: true };
};

const runWorkspace = ({ root, workspace, label, config, outDir }) => {
  const workspacePath = path.resolve(root, workspace.path);
  const artifactDir = path.resolve(outDir, "artifacts", label, workspace.id);
  ensureDir(artifactDir);

  const diagnostics = [];
  const terraform = config.terraform?.binary ?? "terraform";
  const env = {
    ...process.env,
    ...(workspace.env ?? {}),
  };
  if (config.terraform?.plugin_cache_dir) {
    env.TF_PLUGIN_CACHE_DIR = path.resolve(root, config.terraform.plugin_cache_dir);
  }

  const initArgs = [
    ...(config.terraform?.default_args?.init ?? ["-input=false"]),
    ...((workspace.backend_config ?? []).flatMap((file) => [`-backend-config=${file}`])),
  ];
  const init = runCommand(terraform, ["init", ...initArgs], {
    cwd: workspacePath,
    env,
    allowFailure: true,
  });
  if (!init.ok) {
    diagnostics.push(`${workspace.id}/${label}: terraform init failed: ${init.stderr.trim()}`);
    return { initStatus: "failed", schemaStatus: "skipped", planStatus: "skipped", diagnostics };
  }

  const schema = runCommand(terraform, ["providers", "schema", "-json"], {
    cwd: workspacePath,
    env,
    allowFailure: true,
    maxBuffer: 1024 * 1024 * 64,
  });
  let schemaJsonPath;
  if (schema.ok) {
    schemaJsonPath = path.join(artifactDir, "providers.schema.json");
    writeText(schemaJsonPath, schema.stdout);
  } else {
    diagnostics.push(`${workspace.id}/${label}: terraform providers schema failed: ${schema.stderr.trim()}`);
  }

  const planPath = path.join(artifactDir, "tfplan.binary");
  const planArgs = [
    ...(config.terraform?.default_args?.plan ?? ["-input=false", "-lock-timeout=60s"]),
    `-out=${planPath}`,
    ...((workspace.var_files ?? []).flatMap((file) => [`-var-file=${file}`])),
  ];
  if (config.analysis?.refresh === false) planArgs.push("-refresh=false");

  const plan = runCommand(terraform, ["plan", ...planArgs], {
    cwd: workspacePath,
    env,
    allowFailure: true,
    maxBuffer: 1024 * 1024 * 64,
  });
  if (!plan.ok) {
    diagnostics.push(`${workspace.id}/${label}: terraform plan failed: ${plan.stderr.trim()}`);
    return {
      initStatus: "success",
      schemaStatus: schema.ok ? "success" : "failed",
      planStatus: "failed",
      schemaJsonPath,
      diagnostics,
    };
  }

  const show = runCommand(terraform, ["show", "-json", planPath], {
    cwd: workspacePath,
    env,
    allowFailure: true,
    maxBuffer: 1024 * 1024 * 128,
  });
  if (!show.ok) {
    diagnostics.push(`${workspace.id}/${label}: terraform show -json failed: ${show.stderr.trim()}`);
    return {
      initStatus: "success",
      schemaStatus: schema.ok ? "success" : "failed",
      planStatus: "failed",
      schemaJsonPath,
      diagnostics,
    };
  }

  const planJsonPath = path.join(artifactDir, "tfplan.json");
  writeText(planJsonPath, show.stdout);

  return {
    initStatus: "success",
    schemaStatus: schema.ok ? "success" : "failed",
    planStatus: "success",
    schemaJsonPath,
    planJsonPath,
    diagnostics,
  };
};
