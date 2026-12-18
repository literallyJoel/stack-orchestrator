import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";

const read = (path) => JSON.parse(readFileSync(path, "utf8"));
const config = read("release-please-config.json");
const manifest = ".release-please-manifest.json";
const versions = read(manifest);
const previous = JSON.parse(execFileSync("git", ["show", `HEAD^:${manifest}`], { encoding: "utf8" }));
const lock = read("package-lock.json").packages;
const initial = config["initial-version"];
const unpublished = "0.0.0";

assert.deepEqual(Object.keys(versions).sort(), Object.keys(config.packages).sort(),
  "The release manifest and Release Please must list the same components");

// CI checks the PR merge commit, whose first parent is the target branch.
// Start the entire workspace together. Later releases can advance independently.
const firstRelease = Object.values(previous).every((v) => v === unpublished)
  && Object.values(versions).some((v) => v !== unpublished);
for (const [path, version] of Object.entries(versions)) {
  if (firstRelease || (version !== unpublished && previous[path] === unpublished)) {
    assert.equal(version, initial, `${path} must start at ${initial}`);
  }
  if (path === ".") continue;

  const expected = version === unpublished ? initial : version;
  assert.equal(read(`${path}/package.json`).version, expected, `${path}/package.json`);
  assert.equal(lock[path].version, expected, `package-lock.json entry for ${path}`);
  if (path !== "plugins/ui") {
    assert.equal(read(`${path}/plugin.json`).version, expected, `${path}/plugin.json`);
  }
}
