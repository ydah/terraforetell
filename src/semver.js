export const parseVersion = (value) => {
  if (!value) return null;
  const match = String(value).match(/v?(\d+)(?:\.(\d+))?(?:\.(\d+))?/);
  if (!match) return null;
  return {
    major: Number(match[1]),
    minor: Number(match[2] ?? 0),
    patch: Number(match[3] ?? 0),
    original: String(value),
  };
};

export const compareVersions = (left, right) => {
  const a = parseVersion(left);
  const b = parseVersion(right);
  if (!a || !b) return 0;
  for (const key of ["major", "minor", "patch"]) {
    if (a[key] > b[key]) return 1;
    if (a[key] < b[key]) return -1;
  }
  return 0;
};

export const semverJump = (fromVersion, toVersion) => {
  const from = parseVersion(fromVersion);
  const to = parseVersion(toVersion);
  if (!from || !to) return "unknown";
  if (from.major !== to.major) return "major";
  if (from.minor !== to.minor) return "minor";
  if (from.patch !== to.patch) return "patch";
  return "unknown";
};

export const versionFromConstraint = (constraint) => {
  const parsed = parseVersion(constraint);
  if (!parsed) return undefined;
  return `${parsed.major}.${parsed.minor}.${parsed.patch}`;
};
