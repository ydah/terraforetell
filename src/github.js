import fs from "node:fs";
import https from "node:https";
import { renderMarkdown } from "./report.js";

export const defaultCommentMarker = "<!-- terraforetell-report -->";

export const renderGitHubComment = (report, marker = defaultCommentMarker) =>
  `${marker}\n${renderMarkdown(report)}`;

export const upsertPullRequestComment = async ({
  report,
  repo,
  prNumber,
  token,
  marker = defaultCommentMarker,
  dryRun = false,
  transport = githubRequest,
}) => {
  if (!repo) throw new Error("GitHub repo is required, for example owner/repo");
  if (!prNumber) throw new Error("GitHub pull request number is required");

  const body = renderGitHubComment(report, marker);
  if (dryRun) return { action: "dry-run", body };
  if (!token) throw new Error("GitHub token is required unless --dry-run is used");

  const comments = await transport({
    method: "GET",
    pathName: `/repos/${repo}/issues/${prNumber}/comments?per_page=100`,
    token,
  });
  const existing = comments.find((comment) => comment.body?.includes(marker));

  if (existing) {
    const updated = await transport({
      method: "PATCH",
      pathName: `/repos/${repo}/issues/comments/${existing.id}`,
      token,
      body: { body },
    });
    return { action: "updated", id: updated.id, body };
  }

  const created = await transport({
    method: "POST",
    pathName: `/repos/${repo}/issues/${prNumber}/comments`,
    token,
    body: { body },
  });
  return { action: "created", id: created.id, body };
};

export const githubRequest = ({ method, pathName, token, body }) =>
  new Promise((resolve, reject) => {
    const payload = body ? JSON.stringify(body) : undefined;
    const request = https.request(
      {
        host: "api.github.com",
        path: pathName,
        method,
        headers: {
          Accept: "application/vnd.github+json",
          "User-Agent": "terraforetell",
          "X-GitHub-Api-Version": "2022-11-28",
          ...(token ? { Authorization: `Bearer ${token}` } : {}),
          ...(payload
            ? {
                "Content-Type": "application/json",
                "Content-Length": Buffer.byteLength(payload),
              }
            : {}),
        },
      },
      (response) => {
        let responseBody = "";
        response.setEncoding("utf8");
        response.on("data", (chunk) => {
          responseBody += chunk;
        });
        response.on("end", () => {
          const parsed = parseJSONResponse(responseBody);
          if (response.statusCode >= 200 && response.statusCode < 300) {
            resolve(parsed);
            return;
          }
          reject(new Error(`GitHub API ${method} ${pathName} failed ${response.statusCode}: ${responseBody}`));
        });
      },
    );
    request.on("error", reject);
    if (payload) request.write(payload);
    request.end();
  });

export const githubContextFromEnv = (env = process.env) => {
  const repo = env.GITHUB_REPOSITORY;
  const event = parseJSONResponse(env.GITHUB_EVENT_PATH ? readEventFile(env.GITHUB_EVENT_PATH) : "{}");
  const prNumber =
    event.pull_request?.number ??
    event.number ??
    env.GITHUB_REF?.match(/refs\/pull\/(\d+)\//)?.[1];

  return {
    repo,
    prNumber,
    token: env.GITHUB_TOKEN,
  };
};

const parseJSONResponse = (source) => {
  if (!source) return {};
  try {
    return JSON.parse(source);
  } catch {
    return {};
  }
};

const readEventFile = (filePath) => {
  try {
    return fs.readFileSync(filePath, "utf8");
  } catch {
    return "{}";
  }
};
