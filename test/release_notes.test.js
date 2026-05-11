import assert from "node:assert/strict";
import test from "node:test";
import {
  collectReleaseNotes,
  fetchProviderReleaseNotes,
  providerRepoForSource,
} from "../src/release_notes.js";

test("infers provider GitHub release repository", () => {
  assert.equal(
    providerRepoForSource("registry.terraform.io/hashicorp/aws"),
    "hashicorp/terraform-provider-aws",
  );
});

test("fetches release notes within upgrade version range", async () => {
  const notes = await fetchProviderReleaseNotes({
    source: "registry.terraform.io/hashicorp/aws",
    fromVersion: "5.72.1",
    toVersion: "6.0.0",
    transport: async () => [
      release("v5.72.1"),
      release("v5.73.0"),
      release("v6.0.0"),
      release("v6.1.0"),
    ],
  });

  assert.deepEqual(notes.releases.map((item) => item.version), ["5.73.0", "6.0.0"]);
});

test("collects release note limitations without failing analysis", async () => {
  const result = await collectReleaseNotes({
    candidates: [
      {
        kind: "provider",
        source: "example.invalid/provider",
        fromVersion: "1.0.0",
        toVersion: "2.0.0",
      },
    ],
    transport: async () => {
      throw new Error("offline");
    },
  });

  assert.equal(result.releaseNotes.length, 0);
  assert(result.limitations[0].includes("offline"));
});

const release = (tag) => ({
  tag_name: tag,
  name: tag,
  html_url: `https://example.test/${tag}`,
  body: "release body",
});
