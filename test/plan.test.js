import assert from "node:assert/strict";
import test from "node:test";
import { readJSON } from "../src/files.js";
import { comparePlans, normalizePlan, unknownPlanImpacts } from "../src/plan.js";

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

test("ignores configured tag noise when it is the only update", () => {
  const baseline = normalizePlan(planWithTag("old"), {
    ignorePaths: ["tags.LastModifiedBy"],
  });
  const target = normalizePlan(planWithTag("new"), {
    ignorePaths: ["tags.LastModifiedBy"],
  });

  const impacts = comparePlans(baseline, target, {
    workspaceId: "prod",
    workspaceCriticality: "critical",
  });

  assert.equal(impacts.length, 0);
});

test("reports excessive unknown target values", () => {
  const target = normalizePlan({
    resource_changes: Array.from({ length: 3 }, (_, index) => ({
      address: `aws_instance.example[${index}]`,
      mode: "managed",
      type: "aws_instance",
      change: {
        actions: ["no-op"],
        before: {},
        after: {},
        after_unknown: { id: true },
      },
    })),
  });

  const impacts = unknownPlanImpacts(target, {
    workspaceId: "prod",
    workspaceCriticality: "critical",
    maxUnknownImpacts: 2,
  });

  assert.equal(impacts.length, 1);
  assert.equal(impacts[0].kind, "plan_unknowns");
  assert.equal(impacts[0].severity, "high");
});

const planWithTag = (tagValue) => ({
  resource_changes: [
    {
      address: "aws_s3_bucket.logs",
      mode: "managed",
      type: "aws_s3_bucket",
      change: {
        actions: ["update"],
        before: { tags: { LastModifiedBy: "old" } },
        after: { tags: { LastModifiedBy: tagValue } },
      },
    },
  ],
});
