import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { runCLI } from "../src/cli.js";
import {
  parseModuleSource,
  parseRegistrySource,
  resolveModulePair,
} from "../src/module_source.js";

test("parses git source ref and subdir without confusing URL scheme", () => {
  const parsed = parseModuleSource("git::https://github.com/acme/vpc.git//modules/main?ref=v1.2.3");

  assert.equal(parsed.raw, "https://github.com/acme/vpc.git");
  assert.equal(parsed.subdir, "modules/main");
  assert.equal(parsed.ref, "v1.2.3");
});

test("parses public and private registry module sources", () => {
  assert.deepEqual(parseRegistrySource("hashicorp/consul/aws"), {
    host: "registry.terraform.io",
    namespace: "hashicorp",
    name: "consul",
    provider: "aws",
    subdir: undefined,
  });
  assert.equal(parseRegistrySource("app.terraform.io/acme/vpc/aws").host, "app.terraform.io");
});

test("resolves local old/new module roots", async () => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "terraforetell-module-source-"));
  fs.mkdirSync(path.join(root, "old"));
  fs.mkdirSync(path.join(root, "new"));

  const pair = await resolveModulePair({
    oldSource: "./old",
    newSource: "./new",
    baseDir: root,
  });

  assert.equal(pair.oldResolved.kind, "local");
  assert.equal(pair.newResolved.root, path.join(root, "new"));
});

test("module-diff command can resolve local module sources", async () => {
  const stdout = capture();
  const stderr = capture();
  const code = await runCLI(
    [
      "module-diff",
      "--old-source",
      "./test/fixtures/module/base",
      "--new-source",
      "./test/fixtures/module/head",
      "--consumer-root",
      "test/fixtures/module/consumer",
      "--module-call",
      "module.vpc",
    ],
    { cwd: process.cwd(), stdout: stdout.stream, stderr: stderr.stream },
  );

  assert.equal(code, 1);
  const report = JSON.parse(stdout.output);
  assert.equal(report.summary.high, 3);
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
