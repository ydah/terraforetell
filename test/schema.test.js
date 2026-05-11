import assert from "node:assert/strict";
import test from "node:test";
import { readJSON } from "../src/files.js";
import { parseHCLRoot } from "../src/hcl.js";
import { diffProviderSchemas } from "../src/schema.js";

test("reports removed provider attribute with HCL usage", () => {
  const impacts = diffProviderSchemas(
    readJSON("test/fixtures/schema/old.json"),
    readJSON("test/fixtures/schema/new.json"),
    parseHCLRoot("test/fixtures/schema/root"),
    { workspaceId: "prod", workspaceCriticality: "critical" },
  );

  const removed = impacts.find((impact) => impact.change_type === "attribute_removed");
  assert.equal(removed.resource_type, "aws_s3_bucket");
  assert.deepEqual(removed.attribute_path, ["acl"]);
  assert.equal(removed.severity, "high");
  assert.equal(removed.used_by[0].file, "main.tf");
});
