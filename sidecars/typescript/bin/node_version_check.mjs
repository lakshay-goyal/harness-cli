// node_version_check.mjs is plain JavaScript, so it runs on any Node and the launcher can refuse an old one
// with a clear message instead of a syntax error (spec R24, D02).

// minimumMajor and minimumMinor: Node 22.18.0 is the first 22.x that strips TypeScript types by default.
const minimumMajor = 22;
const minimumMinor = 18;

// versionPattern reads "v<major>.<minor>.<patch>" as process.version prints it.
const versionPattern = /^v?(\d+)\.(\d+)\.(\d+)/;

// isSupportedNodeVersion is true for Node 22.18.0 and later; anything it cannot read is false.
export function isSupportedNodeVersion(version) {
  const match = versionPattern.exec(String(version));
  if (match === null) {
    return false;
  }
  const major = Number(match[1]);
  const minor = Number(match[2]);
  if (major !== minimumMajor) {
    return major > minimumMajor;
  }
  return minor >= minimumMinor;
}
