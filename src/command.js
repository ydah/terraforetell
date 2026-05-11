import { spawnSync } from "node:child_process";

export const runCommand = (command, args, options = {}) => {
  const result = spawnSync(command, args, {
    cwd: options.cwd,
    env: options.env,
    encoding: "utf8",
    maxBuffer: options.maxBuffer ?? 1024 * 1024 * 32,
  });

  if (result.error) {
    if (options.allowFailure) {
      return {
        ok: false,
        code: 127,
        stdout: result.stdout ?? "",
        stderr: result.error.message,
      };
    }
    throw result.error;
  }

  const ok = result.status === 0;
  const response = {
    ok,
    code: result.status ?? 1,
    stdout: result.stdout ?? "",
    stderr: result.stderr ?? "",
  };

  if (!ok && !options.allowFailure) {
    const commandLine = [command, ...args].join(" ");
    throw new Error(`${commandLine} failed: ${response.stderr.trim()}`);
  }

  return response;
};
