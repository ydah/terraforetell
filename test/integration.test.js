import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { runCommand } from "../src/command.js";

const terraformAvailable = runCommand("terraform", ["version"], {
  allowFailure: true,
}).ok;

test("terraform CLI can produce providerless plan JSON", { skip: !terraformAvailable }, () => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "terraforetell-tf-"));
  fs.writeFileSync(
    path.join(root, "main.tf"),
    `terraform {\n  required_version = ">= 1.0.0"\n}\n\noutput "example" {\n  value = "ok"\n}\n`,
  );
  const init = runCommand("terraform", ["init", "-input=false", "-backend=false"], {
    cwd: root,
    allowFailure: true,
  });
  assert.equal(init.ok, true, init.stderr);

  const planPath = path.join(root, "tfplan.binary");
  const plan = runCommand("terraform", ["plan", "-input=false", `-out=${planPath}`], {
    cwd: root,
    allowFailure: true,
  });
  assert.equal(plan.ok, true, plan.stderr);

  const show = runCommand("terraform", ["show", "-json", planPath], {
    cwd: root,
    allowFailure: true,
  });
  assert.equal(show.ok, true, show.stderr);
  assert(JSON.parse(show.stdout).format_version);
});
