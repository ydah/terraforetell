import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { runCLI } from "../src/cli.js";
import {
  defaultCommentMarker,
  renderGitHubComment,
  upsertPullRequestComment,
} from "../src/github.js";
import { createReport } from "../src/report.js";

test("renders GitHub comment with stable marker", () => {
  const report = createReport({ baseRef: "main", headRef: "HEAD" });
  const body = renderGitHubComment(report);

  assert(body.startsWith(defaultCommentMarker));
  assert(body.includes("TerraForetell Upgrade Impact Report"));
});

test("upserts existing GitHub comment by marker", async () => {
  const calls = [];
  const report = createReport({ baseRef: "main", headRef: "HEAD" });
  const result = await upsertPullRequestComment({
    report,
    repo: "owner/repo",
    prNumber: 123,
    token: "token",
    transport: async (request) => {
      calls.push(request);
      if (request.method === "GET") return [{ id: 99, body: defaultCommentMarker }];
      return { id: 99 };
    },
  });

  assert.equal(result.action, "updated");
  assert.equal(calls[1].method, "PATCH");
  assert.equal(calls[1].pathName, "/repos/owner/repo/issues/comments/99");
});

test("github-comment dry-run command prints markdown body", async () => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "terraforetell-github-"));
  const reportPath = path.join(root, "report.json");
  fs.writeFileSync(
    reportPath,
    JSON.stringify(createReport({ baseRef: "main", headRef: "HEAD" })),
  );
  const stdout = capture();
  const stderr = capture();

  const code = await runCLI(
    ["github-comment", "--report", reportPath, "--repo", "owner/repo", "--pr", "123", "--dry-run"],
    { cwd: process.cwd(), stdout: stdout.stream, stderr: stderr.stream },
  );

  assert.equal(code, 0);
  assert(stdout.output.includes(defaultCommentMarker));
});

const capture = () => {
  let output = "";
  return {
    stream: {
      write(chunk) {
        output += chunk.toString();
      },
    },
    get output() {
      return output;
    },
  };
};
