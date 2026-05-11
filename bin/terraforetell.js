#!/usr/bin/env node
import { runCLI } from "../src/cli.js";

const code = await runCLI(process.argv.slice(2), {
  cwd: process.cwd(),
  stdout: process.stdout,
  stderr: process.stderr,
});

process.exitCode = code;
