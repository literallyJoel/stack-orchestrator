import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";

const { packages } = JSON.parse(readFileSync("release-please-config.json", "utf8"));
const plugins = Object.keys(packages).filter((path) => path !== ".");
const excluded = packages["."]["exclude-paths"] ?? [];

function git(...args) {
  return execFileSync("git", args, { encoding: "utf8" });
}

function components(files) {
  const paths = plugins.filter((path) => files.some((file) => file.startsWith(path + "/")));
  if (files.some((file) => !excluded.some((path) => file.startsWith(path + "/")))) {
    paths.unshift("app");
  }
  return paths;
}

// Release Please also reads conventional messages in merge bodies and footers.
function releases(message = "") {
  const text = message.replace(/BEGIN_NESTED_COMMIT\s*/g, "\n");
  return /^(?:feat(?:ure)?|fix|perf|revert)(?:\([^\n]*\))?:/im.test(text)
    || /^(?:[\w-]+(?:\([^\n]*\))?!|BREAKING[ -]CHANGE|Release-As):/im.test(text);
}

function check(source, diff, advice) {
  const files = git(...diff, "--no-renames", "--name-only", "-z", "--").split("\0").filter(Boolean);
  const paths = components(files);
  // Release Please assigns an empty commit to every plugin.
  if (files.length && paths.length < 2) return;
  const targets = files.length ? paths.join(", ") : "every plugin";
  console.error(`${source} would add the same release note to ${targets}. ${advice}`);
  process.exitCode = 1;
}

function inputs() {
  const [base, head = "HEAD", title = ""] = process.argv.slice(2);
  if (base) return { base, head, title };
  const { pull_request: pr } = JSON.parse(readFileSync(process.env.GITHUB_EVENT_PATH, "utf8"));
  const override = pr.body?.split("BEGIN_COMMIT_OVERRIDE")[1]?.split("END_COMMIT_OVERRIDE")[0].trim();
  return { base: pr.base.sha, head: pr.head.sha, title: pr.title, override };
}

const { base, head, title, override } = inputs();
if (releases(title) || releases(override)) {
  check("The PR title or commit override", ["diff", `${base}...${head}`],
    "Use a plain title without a release prefix or override. Merge the commits without squashing.");
}

const history = git("log", "-z", "--format=%H%x00%B", `${base}..${head}`, "--").split("\0");
for (let i = 0; i + 1 < history.length; i += 2) {
  const sha = history[i];
  if (!releases(history[i + 1])) continue;
  check(`Commit ${sha.slice(0, 8)}`, ["show", "--format=", "--diff-merges=first-parent", sha],
    "Split it into one release commit per component.");
}
