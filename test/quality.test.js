import assert from "node:assert/strict";
import test from "node:test";
import { readJSON } from "../src/files.js";
import { normalizePlan, comparePlans } from "../src/plan.js";
import { createReport } from "../src/report.js";
import { diffProviderSchemas } from "../src/schema.js";

test("golden report shape remains stable", () => {
  const report = createReport({
    baseRef: "origin/main",
    headRef: "HEAD",
    candidates: [
      {
        id: "cand-provider-aws",
        kind: "provider",
        name: "aws",
        source: "registry.terraform.io/hashicorp/aws",
        fromVersion: "5.72.1",
        toVersion: "6.0.0",
        semverJump: "major",
        detectedFrom: [],
        affectedWorkspaces: ["prod"],
      },
    ],
    workspaces: [{ id: "prod", path: "envs/prod", criticality: "critical" }],
    impacts: [
      {
        workspace_id: "prod",
        kind: "plan_replace",
        severity: "critical",
        confidence: "high",
        resource_address: "aws_db_instance.main",
        message: "aws_db_instance.main is planned for replacement.",
      },
    ],
  });
  report.generated_at = "<generated>";

  assert.deepEqual(report, readJSON("test/fixtures/golden/report.json"));
});

test("report never includes raw sensitive plan values", () => {
  const baseline = normalizePlan(readJSON("test/fixtures/plan/base.json"));
  const target = normalizePlan(readJSON("test/fixtures/plan/head.json"));
  const report = createReport({
    impacts: comparePlans(baseline, target, {
      workspaceId: "prod",
      workspaceCriticality: "critical",
    }),
  });
  const serialized = JSON.stringify(report);

  assert(!serialized.includes("\"old\""));
  assert(!serialized.includes("\"new\""));
});

test("schema diff handles large schemas within target budget", () => {
  const oldSchema = largeSchema(800, true);
  const newSchema = largeSchema(800, false);
  const started = Date.now();
  const impacts = diffProviderSchemas(oldSchema, newSchema, null, {
    workspaceId: "perf",
    workspaceCriticality: "medium",
  });
  const elapsed = Date.now() - started;

  assert.equal(impacts.length, 800);
  assert(elapsed < 5000, `schema diff took ${elapsed}ms`);
});

const largeSchema = (count, includeLegacy) => ({
  provider_schemas: {
    "registry.terraform.io/hashicorp/aws": {
      resource_schemas: Object.fromEntries(
        Array.from({ length: count }, (_, index) => [
          `aws_test_${index}`,
          {
            block: {
              attributes: {
                name: { type: "string", optional: true },
                ...(includeLegacy ? { legacy: { type: "string", optional: true } } : {}),
              },
            },
          },
        ]),
      ),
      data_source_schemas: {},
    },
  },
});
