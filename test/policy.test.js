import assert from "node:assert/strict";
import test from "node:test";
import { shouldBlock } from "../src/policy.js";

test("blocks when unknown impact policy threshold is exceeded", () => {
  const blocked = shouldBlock(
    {
      workspaces: [{ id: "prod", criticality: "critical" }],
      impacts: [
        {
          kind: "plan_unknowns",
          workspace_id: "prod",
          severity: "medium",
          affected_resources: 6,
        },
      ],
    },
    {
      policy: {
        fail_on: [{ severity: "critical" }],
        max_unknown_impacts: 5,
      },
    },
  );

  assert.equal(blocked, true);
});
