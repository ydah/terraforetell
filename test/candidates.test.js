import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { detectCandidates } from "../src/candidates.js";
import { runCommand } from "../src/command.js";
import { defaultConfig } from "../src/config.js";
import { resolveWorkspaces } from "../src/workspace.js";

test("detects provider lockfile upgrade from git diff", () => {
  const cwd = fs.mkdtempSync(path.join(os.tmpdir(), "terraforetell-test-"));
  fs.writeFileSync(
    path.join(cwd, ".terraform.lock.hcl"),
    `provider "registry.terraform.io/hashicorp/aws" {\n  version = "5.72.1"\n}\n`,
  );
  fs.writeFileSync(path.join(cwd, "main.tf"), `resource "aws_s3_bucket" "logs" {}\n`);

  runCommand("git", ["init"], { cwd });
  runCommand("git", ["add", "."], { cwd });
  runCommand(
    "git",
    ["-c", "user.email=test@example.com", "-c", "user.name=Test", "commit", "-m", "base"],
    { cwd },
  );
  const base = runCommand("git", ["rev-parse", "HEAD"], { cwd }).stdout.trim();

  fs.writeFileSync(
    path.join(cwd, ".terraform.lock.hcl"),
    `provider "registry.terraform.io/hashicorp/aws" {\n  version = "6.0.0"\n}\n`,
  );
  runCommand("git", ["add", "."], { cwd });
  runCommand(
    "git",
    ["-c", "user.email=test@example.com", "-c", "user.name=Test", "commit", "-m", "head"],
    { cwd },
  );
  const head = runCommand("git", ["rev-parse", "HEAD"], { cwd }).stdout.trim();
  const config = defaultConfig();
  const workspaces = resolveWorkspaces(cwd, config, [".terraform.lock.hcl"], []);

  const result = detectCandidates({
    cwd,
    baseRef: base,
    headRef: head,
    config,
    workspaces,
  });

  assert.equal(result.candidates.length, 1);
  assert.equal(result.candidates[0].kind, "provider");
  assert.equal(result.candidates[0].toVersion, "6.0.0");
  assert.equal(result.candidates[0].semverJump, "major");
});

test("detects local module content changes as module candidate", () => {
  const cwd = fs.mkdtempSync(path.join(os.tmpdir(), "terraforetell-local-module-"));
  writeLocalModuleFixture(cwd, true);
  commitAll(cwd, "base");
  const base = revParse(cwd);

  writeLocalModuleFixture(cwd, false);
  commitAll(cwd, "head");
  const head = revParse(cwd);
  const config = {
    ...defaultConfig(),
    workspaces: [
      {
        id: "prod",
        path: "envs/prod",
        criticality: "critical",
      },
    ],
  };
  const workspaces = resolveWorkspaces(cwd, config, ["modules/vpc/outputs.tf"], []);

  const result = detectCandidates({
    cwd,
    baseRef: base,
    headRef: head,
    config,
    workspaces,
  });

  const candidate = result.candidates.find((item) => item.kind === "module");
  assert.equal(candidate.localPath, "modules/vpc");
  assert.equal(candidate.moduleCall, "module.vpc");
});

const writeLocalModuleFixture = (cwd, includeOutput) => {
  fs.mkdirSync(path.join(cwd, "envs/prod"), { recursive: true });
  fs.mkdirSync(path.join(cwd, "modules/vpc"), { recursive: true });
  fs.writeFileSync(
    path.join(cwd, "envs/prod/main.tf"),
    `module "vpc" {\n  source = "../../modules/vpc"\n}\n\noutput "ids" {\n  value = module.vpc.subnet_ids\n}\n`,
  );
  fs.writeFileSync(
    path.join(cwd, "modules/vpc/outputs.tf"),
    includeOutput ? `output "subnet_ids" {\n  value = []\n}\n` : "",
  );
};

const commitAll = (cwd, message) => {
  runCommand("git", ["init"], { cwd, allowFailure: true });
  runCommand("git", ["add", "."], { cwd });
  runCommand(
    "git",
    ["-c", "user.email=test@example.com", "-c", "user.name=Test", "commit", "-m", message],
    { cwd },
  );
};

const revParse = (cwd) => runCommand("git", ["rev-parse", "HEAD"], { cwd }).stdout.trim();
