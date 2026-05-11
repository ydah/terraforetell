import assert from "node:assert/strict";
import path from "node:path";
import test from "node:test";
import { loadConfig } from "../src/config.js";

const fixture = (name) => path.resolve("test/fixtures", name);

test("loads workspace policy from yaml config", () => {
  const config = loadConfig(fixture("config"), ".terraforetell.yaml");

  assert.equal(config.workspaces[0].id, "prod-network");
  assert.equal(config.workspaces[0].criticality, "critical");
  assert.deepEqual(config.workspaces[0].owners, ["team-platform"]);
  assert.deepEqual(config.policy.fail_on[1], {
    severity: "high",
    workspace_criticality: "critical",
  });
});
