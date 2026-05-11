import assert from "node:assert/strict";
import test from "node:test";
import { Writable } from "node:stream";
import { runCLI } from "../src/cli.js";

const capture = () => {
  let output = "";
  const stream = new Writable({
    write(chunk, _encoding, callback) {
      output += chunk.toString();
      callback();
    },
  });
  return { stream, get output() { return output; } };
};

test("schema-diff command emits report json", async () => {
  const stdout = capture();
  const stderr = capture();
  const code = await runCLI(
    [
      "schema-diff",
      "--old",
      "test/fixtures/schema/old.json",
      "--new",
      "test/fixtures/schema/new.json",
      "--hcl-root",
      "test/fixtures/schema/root",
    ],
    { cwd: process.cwd(), stdout: stdout.stream, stderr: stderr.stream },
  );

  assert.equal(code, 1);
  const report = JSON.parse(stdout.output);
  assert.equal(report.summary.high, 1);
});
