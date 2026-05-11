import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { runCLI } from "../src/cli.js";
import { runCommand } from "../src/command.js";
import { readJSON } from "../src/files.js";

test("analyze automatically reports local module API breakage", async () => {
  const cwd = fs.mkdtempSync(path.join(os.tmpdir(), "terraforetell-analyze-local-"));
  writeFixture(cwd, true);
  commitAll(cwd, "base");
  const base = revParse(cwd);

  writeFixture(cwd, false);
  commitAll(cwd, "head");
  const head = revParse(cwd);
  const stdout = capture();
  const stderr = capture();

  const code = await runCLI(
    [
      "analyze",
      "--base-ref",
      base,
      "--head-ref",
      head,
      "--config",
      ".terraforetell.yaml",
      "--out-dir",
      "out",
      "--format",
      "json",
    ],
    { cwd, stdout: stdout.stream, stderr: stderr.stream },
  );

  const report = readJSON(path.join(cwd, "out/report.json"));
  assert.equal(code, 1);
  assert(report.candidates.some((candidate) => candidate.localPath === "modules/vpc"));
  assert(report.impacts.some((impact) => impact.kind === "module_api" && impact.change_type === "removed"));
});

const writeFixture = (cwd, includeOutput) => {
  fs.mkdirSync(path.join(cwd, "envs/prod"), { recursive: true });
  fs.mkdirSync(path.join(cwd, "modules/vpc"), { recursive: true });
  fs.writeFileSync(
    path.join(cwd, ".terraforetell.yaml"),
    `version: 1\nworkspaces:\n  - id: prod\n    path: envs/prod\n    criticality: critical\n`,
  );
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

const capture = () => {
  let output = "";
  return {
    stream: {
      write(chunk) {
        output += chunk.toString();
      },
    },
    get output() {
      return output;
    },
  };
};
