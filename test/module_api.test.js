import assert from "node:assert/strict";
import test from "node:test";
import { diffModuleApi } from "../src/module_api.js";

test("reports required variable added and referenced output removed", () => {
  const result = diffModuleApi({
    oldRoot: "test/fixtures/module/base",
    newRoot: "test/fixtures/module/head",
    consumerRoot: "test/fixtures/module/consumer",
    source: "app.terraform.io/acme/vpc/aws",
    fromVersion: "2.9.0",
    toVersion: "2.10.0",
    moduleCall: "module.vpc",
    workspaceId: "prod",
    workspaceCriticality: "critical",
  });

  assert(result.changes.some((change) => change.change_type === "default_removed"));
  const outputRemoved = result.changes.find(
    (change) => change.object_kind === "output" && change.change_type === "removed",
  );
  assert.equal(outputRemoved.severity, "high");
  assert.equal(outputRemoved.consumer_references[0].reference, "module.vpc.subnet_ids");
  assert.equal(result.semver.verdict, "SEMVER_VIOLATION");
});
