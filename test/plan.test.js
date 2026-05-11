import assert from "node:assert/strict";
import test from "node:test";
import { readJSON } from "../src/files.js";
import { comparePlans, normalizePlan } from "../src/plan.js";

test("detects target replacement that was no-op in baseline", () => {
  const baseline = normalizePlan(readJSON("test/fixtures/plan/base.json"), {
    workspaceId: "prod",
  });
  const target = normalizePlan(readJSON("test/fixtures/plan/head.json"), {
    workspaceId: "prod",
  });

  const impacts = comparePlans(baseline, target, {
    workspaceId: "prod",
    workspaceCriticality: "critical",
  });

  assert.equal(impacts.length, 1);
  assert.equal(impacts[0].kind, "plan_replace");
  assert.equal(impacts[0].severity, "critical");
  assert.deepEqual(impacts[0].replace_paths, [["engine_version"]]);
  assert(!JSON.stringify(target).includes("new"));
});
