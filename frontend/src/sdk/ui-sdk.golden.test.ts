import ts from "typescript";
import { expect, it } from "vitest";

// The SDK's declarations, which plugins build against, must match
// ui-sdk.golden.d.ts. Paths are relative to frontend/, where vitest runs.
const entry = "src/sdk/index.ts";
const golden = "src/sdk/ui-sdk.golden.d.ts";
const spec = "../docs/plugins/ui-sdk.md";

function declarations(): string {
  const config = ts.readConfigFile("tsconfig.json", ts.sys.readFile);
  const parsed = ts.parseJsonConfigFileContent(config.config, ts.sys, ".");
  const options = { ...parsed.options, declaration: true, emitDeclarationOnly: true, noEmit: false };
  const program = ts.createProgram([entry], options);
  let text = "";
  program.emit(program.getSourceFile(entry), (fileName, data) => {
    if (fileName.endsWith(".d.ts")) text = data;
  });
  return text;
}

it("matches ui-sdk.golden.d.ts, which records the spec's version", () => {
  const version = /^Version: (\S+)$/m.exec(ts.sys.readFile(spec) ?? "")?.[1];
  if (!version) throw new Error(`${spec} has no Version line`);
  const header = `// version ${version}\n`;
  const want = header + declarations();
  const old = ts.sys.readFile(golden) ?? "";

  if (import.meta.env.UPDATE_GOLDEN) {
    if (old.startsWith(header) && old !== want) {
      throw new Error(`the SDK changed but ${spec} is still at version ${version}: raise its version first, then update`);
    }
    ts.sys.writeFile(golden, want);
    return;
  }
  expect(old, `the SDK differs from ${golden}. If the change is deliberate, raise the Version in ${spec}, then run UPDATE_GOLDEN=1 npx vitest run src/sdk/ui-sdk.golden.test.ts and commit the golden file`).toBe(want);
}, 60_000); // compiling the SDK takes several seconds
