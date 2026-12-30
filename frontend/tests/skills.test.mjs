// How a change the AI suggests to a skill is shown.
import assert from "node:assert/strict";
import { test } from "node:test";
import { createServer } from "vite";

const server = await createServer({ configFile: false, server: { middlewareMode: true, hmr: false }, optimizeDeps: { noDiscovery: true } });
const { lineDiff } = await server.ssrLoadModule("/src/lib/linediff.ts");
test.after(() => server.close());

const show = (a, b) => lineDiff(a, b).map((l) => ({ same: " ", add: "+", del: "-" })[l.kind] + l.text);

test("only the lines that changed are marked", () => {
  assert.deepEqual(show("a\nb\nc", "a\nx\nc\nd"), [" a", "-b", "+x", " c", "+d"]);
  assert.deepEqual(show("a\nb", "a\nb"), [" a", " b"]);
  assert.deepEqual(show("", "a\nb"), ["+a", "+b"]);
  assert.deepEqual(show("a", ""), ["-a"]);
});
