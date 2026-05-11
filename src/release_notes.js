import https from "node:https";
import { compareVersions } from "./semver.js";

export const providerRepoForSource = (source) => {
  const normalized = String(source ?? "").replace(/^registry\.terraform\.io\//, "");
  const [namespace, provider] = normalized.split("/");
  if (!namespace || !provider) return undefined;
  return `${namespace}/terraform-provider-${provider}`;
};

export const fetchProviderReleaseNotes = async ({
  source,
  repo,
  fromVersion,
  toVersion,
  token,
  transport = githubReleasesRequest,
}) => {
  const releaseRepo = repo ?? providerRepoForSource(source);
  if (!releaseRepo) {
    throw new Error(`cannot infer release note repository for provider ${source}`);
  }

  const releases = await transport({ repo: releaseRepo, token });
  const selected = releases
    .map(normalizeRelease)
    .filter((release) => release.version)
    .filter((release) => versionInRange(release.version, fromVersion, toVersion))
    .sort((left, right) => compareVersions(left.version, right.version));

  return {
    provider: source,
    repo: releaseRepo,
    from_version: fromVersion,
    to_version: toVersion,
    releases: selected,
  };
};

export const collectReleaseNotes = async ({ candidates, token, transport }) => {
  const releaseNotes = [];
  const limitations = [];

  for (const candidate of candidates) {
    if (candidate.kind !== "provider") continue;
    if (!candidate.fromVersion || !candidate.toVersion) continue;

    try {
      releaseNotes.push(
        await fetchProviderReleaseNotes({
          source: candidate.source,
          fromVersion: candidate.fromVersion,
          toVersion: candidate.toVersion,
          token,
          transport,
        }),
      );
    } catch (error) {
      limitations.push(`release notes skipped for ${candidate.source}: ${error.message}`);
    }
  }

  return { releaseNotes, limitations };
};

export const renderReleaseNotesMarkdown = (notes) => {
  const lines = [];
  for (const providerNotes of notes ?? []) {
    if (providerNotes.releases.length === 0) continue;
    lines.push(`#### ${providerNotes.provider}`);
    lines.push("");
    for (const release of providerNotes.releases) {
      lines.push(`- ${release.name} (${release.url})`);
    }
    lines.push("");
  }
  return lines.join("\n");
};

export const githubReleasesRequest = ({ repo, token }) =>
  new Promise((resolve, reject) => {
    const request = https.request(
      {
        host: "api.github.com",
        path: `/repos/${repo}/releases?per_page=100`,
        method: "GET",
        headers: {
          Accept: "application/vnd.github+json",
          "User-Agent": "terraforetell",
          "X-GitHub-Api-Version": "2022-11-28",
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
          if (response.statusCode >= 200 && response.statusCode < 300) {
            resolve(JSON.parse(body || "[]"));
            return;
          }
          reject(new Error(`GitHub releases request failed ${response.statusCode}: ${body}`));
        });
      },
    );
    request.on("error", reject);
    request.end();
  });

const normalizeRelease = (release) => ({
  version: normalizeVersion(release.tag_name ?? release.name),
  name: release.name ?? release.tag_name,
  tag_name: release.tag_name,
  url: release.html_url,
  published_at: release.published_at,
  body: summarizeBody(release.body),
});

const normalizeVersion = (value) => {
  const match = String(value ?? "").match(/v?(\d+\.\d+\.\d+(?:[-+][A-Za-z0-9_.-]+)?)/);
  return match?.[1];
};

const versionInRange = (version, fromVersion, toVersion) => {
  if (fromVersion && compareVersions(version, fromVersion) <= 0) return false;
  if (toVersion && compareVersions(version, toVersion) > 0) return false;
  return true;
};

const summarizeBody = (body) => {
  if (!body) return "";
  const lines = body
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean)
    .slice(0, 20);
  return lines.join("\n");
};
