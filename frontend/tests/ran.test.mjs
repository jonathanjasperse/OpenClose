// The mark beside commands the user ran before.
import assert from "node:assert/strict";
import { test } from "node:test";
import { createServer } from "vite";

const server = await createServer({ configFile: false, server: { middlewareMode: true, hmr: false }, optimizeDeps: { noDiscovery: true } });
const { markRan, ranAt } = await server.ssrLoadModule("/src/lib/run.ts");
test.after(() => server.close());

const now = new Date(2026, 11, 22, 15, 30);
test("says when a command was run", () => {
  assert.match(ranAt(new Date(2026, 11, 22, 1, 44).getTime(), now), /^Ran 0?1:44/);
  assert.equal(ranAt(new Date(2026, 11, 21, 23, 59).getTime(), now), "Ran yesterday");
  assert.match(ranAt(new Date(2026, 11, 3).getTime(), now), /^Ran .*3/);
  assert.doesNotMatch(ranAt(new Date(2026, 11, 3).getTime(), now), /2026/);
  assert.match(ranAt(new Date(2025, 11, 3).getTime(), now), /2025/);
});

test("marks only the commands that were run", () => {
  const button = (run) => ({ dataset: { run: JSON.stringify(run) }, parentElement: { dataset: {} }, setAttribute() {}, title: "Run" });
  const used = button(["cd web", "npm start"]), other = button(["npm test"]);
  markRan({ querySelectorAll: () => [used, other] }, { "cd web\nnpm start": Date.now() });
  assert.match(used.parentElement.dataset.ran, /^Ran /);
  assert.match(used.title, /^Run again/);
  assert.equal(other.parentElement.dataset.ran, undefined);
  assert.equal(other.title, "Run");
});
