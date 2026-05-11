import assert from "node:assert/strict";
import test from "node:test";
import { renderUnifiedDiff, suggestFixes } from "../src/codemod.js";

test("suggests scoped HCL attribute rename from rulepack", () => {
  const patches = suggestFixes({
    report: reportFor("main.tf"),
    rulepackPaths: ["rulepacks/aws.yaml"],
    hclRoot: "test/fixtures/codemod",
  });
  const diff = renderUnifiedDiff(patches);

  assert.equal(patches.length, 1);
  assert(diff.includes("-  acl    = \"private\""));
  assert(diff.includes("+  access_control    = \"private\""));
  assert(!diff.includes("public-read"));
});

test("suggests .tf.json whole-file attribute rename", () => {
  const patches = suggestFixes({
    report: reportFor("main.tf.json"),
    rulepackPaths: ["rulepacks/aws.yaml"],
    hclRoot: "test/fixtures/codemod",
  });
  const diff = renderUnifiedDiff(patches);

  assert.equal(patches.length, 1);
  assert(diff.includes("-        \"acl\": \"private\""));
  assert(diff.includes("+        \"access_control\": \"private\""));
});

const reportFor = (file) => ({
  impacts: [
    {
      kind: "provider_schema",
      provider: "registry.terraform.io/hashicorp/aws",
      resource_type: "aws_s3_bucket",
      change_type: "attribute_removed",
      attribute_path: ["acl"],
      used_by: [
        {
          address: "aws_s3_bucket.logs",
          file,
          line: 3,
        },
      ],
    },
  ],
});
