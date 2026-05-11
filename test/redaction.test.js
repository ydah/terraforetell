import assert from "node:assert/strict";
import test from "node:test";
import { normalizePlan } from "../src/plan.js";
import { redactSensitive } from "../src/redact.js";

test("redacts values by additional sensitive key patterns", () => {
  const normalized = normalizePlan(
    {
      resource_changes: [
        {
          address: "aws_db_instance.main",
          mode: "managed",
          type: "aws_db_instance",
          change: {
            actions: ["update"],
            before: { admin_password: "plain-before" },
            after: { admin_password: "plain-after" },
          },
        },
      ],
    },
    { sensitivePatterns: ["(?i)password"] },
  );

  const serialized = JSON.stringify(normalized);
  assert(!serialized.includes("plain-before"));
  assert(!serialized.includes("plain-after"));
  assert.equal(
    redactSensitive({ admin_password: "plain-after" }, undefined, undefined, ["(?i)password"]).admin_password,
    "<sensitive>",
  );
});
