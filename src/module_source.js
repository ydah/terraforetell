import crypto from "node:crypto";
import fs from "node:fs";
import https from "node:https";
import path from "node:path";
import { runCommand } from "./command.js";
import { compareVersions } from "./semver.js";
import { directoryExists, ensureDir, fileExists, writeText } from "./files.js";

export const resolveModulePair = async ({
  source,
  oldSource,
  newSource,
  fromVersion,
  toVersion,
  baseDir,
  cacheDir,
  token,
  env = process.env,
}) => {
  if (!source && (!oldSource || !newSource)) {
    throw new Error("module source resolver requires --source or both --old-source and --new-source");
  }

  const oldResolved = await resolveModuleSource({
    source: oldSource ?? source,
    version: fromVersion,
    baseDir,
    cacheDir,
    token,
    env,
  });
  const newResolved = await resolveModuleSource({
    source: newSource ?? source,
    version: toVersion,
    baseDir,
    cacheDir,
    token,
    env,
  });

  return { oldResolved, newResolved };
};

export const resolveModuleSource = async ({
  source,
  version,
  baseDir = process.cwd(),
  cacheDir = path.resolve(baseDir, ".terraforetell/module-cache"),
  token,
  env = process.env,
}) => {
  if (!source) throw new Error("module source is required");

  if (isLocalSource(source)) {
    const resolved = path.resolve(baseDir, source);
    if (!directoryExists(resolved)) {
      throw new Error(`local module source not found: ${resolved}`);
    }
    return {
      kind: "local",
      source,
      version,
      root: resolved,
    };
  }

  if (isGitSource(source)) {
    return resolveGitModuleSource({ source, version, baseDir, cacheDir });
  }

  return resolveRegistryModuleSource({
    source,
    version,
    cacheDir,
    token: token ?? registryTokenForSource(source, env),
  });
};

export const parseModuleSource = (source) => {
  const withoutPrefix = source.replace(/^git::/, "");
  const schemeIndex = withoutPrefix.indexOf("://");
  const searchFrom = schemeIndex === -1 ? 0 : schemeIndex + 3;
  const subdirIndex = withoutPrefix.indexOf("//", searchFrom);
  const sourceWithQuery =
    subdirIndex === -1 ? withoutPrefix : withoutPrefix.slice(0, subdirIndex);
  const subdirAndQuery =
    subdirIndex === -1 ? "" : withoutPrefix.slice(subdirIndex + 2);
  const queryIndex = sourceWithQuery.indexOf("?");
  const raw = queryIndex === -1 ? sourceWithQuery : sourceWithQuery.slice(0, queryIndex);
  const rawQuery = queryIndex === -1 ? "" : sourceWithQuery.slice(queryIndex + 1);
  const subdirQueryIndex = subdirAndQuery.indexOf("?");
  const subdir =
    subdirAndQuery && subdirQueryIndex === -1
      ? subdirAndQuery
      : subdirAndQuery.slice(0, Math.max(0, subdirQueryIndex));
  const query =
    subdirQueryIndex === -1
      ? rawQuery
      : [rawQuery, subdirAndQuery.slice(subdirQueryIndex + 1)].filter(Boolean).join("&");
  const params = new URLSearchParams(query);

  return {
    raw,
    query,
    subdir: subdir || undefined,
    ref: params.get("ref") ?? undefined,
  };
};

export const parseRegistrySource = (source) => {
  const parsed = parseModuleSource(source);
  const parts = parsed.raw.split("/").filter(Boolean);

  if (parts.length === 3) {
    return {
      host: "registry.terraform.io",
      namespace: parts[0],
      name: parts[1],
      provider: parts[2],
      subdir: parsed.subdir,
    };
  }

  if (parts.length === 4) {
    return {
      host: parts[0],
      namespace: parts[1],
      name: parts[2],
      provider: parts[3],
      subdir: parsed.subdir,
    };
  }

  throw new Error(`unsupported registry module source: ${source}`);
};

const resolveRegistryModuleSource = async ({ source, version, cacheDir, token }) => {
  const registry = parseRegistrySource(source);
  const selectedVersion = version ?? await latestRegistryVersion(registry, token);
  const cacheKey = cacheKeyFor(["registry", source, selectedVersion]);
  const destination = path.join(cacheDir, cacheKey);
  const root = registry.subdir ? path.join(destination, registry.subdir) : destination;

  if (directoryExists(root)) {
    return {
      kind: "registry",
      source,
      version: selectedVersion,
      root,
      cacheDir: destination,
    };
  }

  ensureDir(destination);
  const download = await registryDownloadLocation(registry, selectedVersion, token);
  await materializeDownloadLocation({ location: download, destination, cacheDir });

  if (!directoryExists(root)) {
    throw new Error(`registry module subdir not found after download: ${root}`);
  }

  return {
    kind: "registry",
    source,
    version: selectedVersion,
    root,
    cacheDir: destination,
  };
};

const resolveGitModuleSource = async ({ source, version, baseDir, cacheDir }) => {
  const parsed = parseModuleSource(source);
  const ref = version ?? parsed.ref;
  const cloneSource = parsed.raw;
  const cacheKey = cacheKeyFor(["git", cloneSource, ref ?? "HEAD"]);
  const destination = path.join(cacheDir, cacheKey);
  const root = parsed.subdir ? path.join(destination, parsed.subdir) : destination;

  if (!directoryExists(destination)) {
    ensureDir(cacheDir);
    const args = ["clone", "--depth", "1"];
    if (ref) args.push("--branch", ref);
    args.push(cloneSource, destination);
    const clone = runCommand("git", args, { cwd: baseDir, allowFailure: true });
    if (!clone.ok) {
      throw new Error(`git module clone failed for ${redactURL(cloneSource)}: ${clone.stderr.trim()}`);
    }
  }

  if (!directoryExists(root)) {
    throw new Error(`git module subdir not found: ${root}`);
  }

  return {
    kind: "git",
    source,
    version: ref,
    root,
    cacheDir: destination,
  };
};

const materializeDownloadLocation = async ({ location, destination, cacheDir }) => {
  if (isGitSource(location)) {
    const resolved = await resolveGitModuleSource({
      source: location,
      baseDir: destination,
      cacheDir,
    });
    copyDirectory(resolved.root, destination);
    return;
  }

  const archivePath = path.join(destination, "module-download");
  await downloadFile(location, archivePath);
  extractArchive(archivePath, destination);
};

const registryDownloadLocation = async (registry, version, token) => {
  const pathName = `/v1/modules/${registry.namespace}/${registry.name}/${registry.provider}/${version}/download`;
  const response = await requestRegistry({
    host: registry.host,
    pathName,
    token,
    accept: "application/json",
  });
  const header = response.headers["x-terraform-get"];
  if (!header) {
    throw new Error(`registry did not return x-terraform-get for ${registry.namespace}/${registry.name}/${registry.provider}`);
  }
  return Array.isArray(header) ? header[0] : header;
};

const latestRegistryVersion = async (registry, token) => {
  const pathName = `/v1/modules/${registry.namespace}/${registry.name}/${registry.provider}/versions`;
  const response = await requestRegistry({
    host: registry.host,
    pathName,
    token,
    accept: "application/json",
  });
  const body = JSON.parse(response.body || "{}");
  const versions = (body.modules?.[0]?.versions ?? body.versions ?? [])
    .map((item) => item.version)
    .filter(Boolean)
    .sort(compareVersions);
  const latest = versions.at(-1);
  if (!latest) {
    throw new Error(`registry returned no versions for ${registry.namespace}/${registry.name}/${registry.provider}`);
  }
  return latest;
};

const requestRegistry = ({ host, pathName, token, accept }) =>
  new Promise((resolve, reject) => {
    const request = https.request(
      {
        host,
        path: pathName,
        method: "GET",
        headers: {
          Accept: accept,
          ...(token ? { Authorization: `Bearer ${token}` } : {}),
        },
      },
      (response) => {
        let body = "";
        response.setEncoding("utf8");
        response.on("data", (chunk) => {
          body += chunk;
        });
        response.on("end", () => {
          if (response.statusCode >= 200 && response.statusCode < 400) {
            resolve({ headers: response.headers, body, statusCode: response.statusCode });
            return;
          }
          reject(new Error(`registry request failed ${response.statusCode}: ${body}`));
        });
      },
    );
    request.on("error", reject);
    request.end();
  });

const downloadFile = (url, destination) =>
  new Promise((resolve, reject) => {
    const file = fs.createWriteStream(destination);
    https.get(url, (response) => {
      if (response.statusCode >= 300 && response.statusCode < 400 && response.headers.location) {
        file.close();
        fs.rmSync(destination, { force: true });
        downloadFile(response.headers.location, destination).then(resolve, reject);
        return;
      }
      if (response.statusCode !== 200) {
        file.close();
        reject(new Error(`download failed ${response.statusCode}: ${url}`));
        return;
      }
      response.pipe(file);
      file.on("finish", () => {
        file.close(resolve);
      });
    }).on("error", reject);
  });

const extractArchive = (archivePath, destination) => {
  if (archivePath.endsWith(".zip") || archiveLooksLikeZip(archivePath)) {
    const unzip = runCommand("unzip", ["-q", archivePath, "-d", destination], {
      allowFailure: true,
    });
    if (!unzip.ok) throw new Error(`unzip failed: ${unzip.stderr.trim()}`);
    return;
  }

  const tar = runCommand("tar", ["-xf", archivePath, "-C", destination], {
    allowFailure: true,
  });
  if (!tar.ok) throw new Error(`tar extraction failed: ${tar.stderr.trim()}`);
};

const copyDirectory = (source, destination) => {
  ensureDir(destination);
  for (const entry of fs.readdirSync(source, { withFileTypes: true })) {
    if (entry.name === ".git") continue;
    const from = path.join(source, entry.name);
    const to = path.join(destination, entry.name);
    if (entry.isDirectory()) {
      copyDirectory(from, to);
      continue;
    }
    if (entry.isFile()) {
      fs.copyFileSync(from, to);
    }
  }
};

const isLocalSource = (source) =>
  source.startsWith("./") || source.startsWith("../") || path.isAbsolute(source);

const isGitSource = (source) => {
  const parsed = parseModuleSource(source);
  return (
    source.startsWith("git::") ||
    parsed.raw.endsWith(".git") ||
    parsed.raw.startsWith("ssh://") ||
    parsed.raw.startsWith("git@")
  );
};

const registryTokenForSource = (source, env) => {
  const host = safeRegistryHost(source);
  const hostKey = host.replace(/\./g, "_");
  return (
    env[`TF_TOKEN_${host}`] ??
    env[`TF_TOKEN_${hostKey}`] ??
    env.TERRAFORM_REGISTRY_TOKEN ??
    env.TFE_TOKEN
  );
};

const safeRegistryHost = (source) => {
  try {
    return parseRegistrySource(source).host;
  } catch {
    return "registry.terraform.io";
  }
};

const cacheKeyFor = (parts) =>
  crypto.createHash("sha256").update(parts.join("\0")).digest("hex").slice(0, 16);

const archiveLooksLikeZip = (archivePath) => {
  if (!fileExists(archivePath)) return false;
  const fd = fs.openSync(archivePath, "r");
  const buffer = Buffer.alloc(4);
  fs.readSync(fd, buffer, 0, 4, 0);
  fs.closeSync(fd);
  return buffer[0] === 0x50 && buffer[1] === 0x4b;
};

const redactURL = (url) => url.replace(/:\/\/[^/@]+@/, "://<redacted>@");

export const writeModuleSourceManifest = (filePath, resolved) => {
  writeText(`${filePath}`, `${JSON.stringify(resolved, null, 2)}\n`);
};
