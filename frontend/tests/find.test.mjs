// Finding text in a chat (Ctrl+F): the matching rules, with no webview. The
// box itself, highlighting and scrolling are checked in the app.
import { test } from "node:test";
import assert from "node:assert/strict";
import { createServer } from "vite";

const load = async (fn) => {
  const server = await createServer({ configFile: false, server: { middlewareMode: true, hmr: false }, esbuild: { jsx: "automatic" }, optimizeDeps: { noDiscovery: true } });
  try { await fn(server); } finally { await server.close(); }
};

test("matches ignore case, keep their places and never overlap", () => load(async (server) => {
  const { fold, positions } = await server.ssrLoadModule("/src/lib/find.ts");
  assert.deepEqual(positions("Paris is in France. PARIS!", "paris"), [[0, 5], [20, 25]]);
  assert.deepEqual(positions("aaaa", "aa"), [[0, 2], [2, 4]]);
  // Lower-casing that would change the length (İ) leaves the letter alone,
  // so positions still line up with the text on screen.
  assert.equal(fold("İstanbul").length, "İstanbul".length);
  assert.deepEqual(positions("İstanbul and Ankara", "ankara"), [[13, 19]]);
  // Line breaks and no-break spaces look like spaces, so they match one.
  assert.deepEqual(positions("first\nsecond", "first second"), [[0, 12]]);
  assert.deepEqual(positions("10 GB", "10 gb"), [[0, 5]]);
  // Nothing typed, or only spaces, finds nothing.
  assert.deepEqual(positions("some text", ""), []);
  assert.deepEqual(positions("some text", "   "), []);
  // A line break between blocks on screen is joined in as \u0000, which no
  // search contains, so a match never runs from one paragraph into the next.
  assert.deepEqual(positions("end\u0000start", "end start"), []);
  assert.deepEqual(positions("end\u0000start", "endstart"), []);
}));

test("long chats stop counting at a thousand", () => load(async (server) => {
  const { positions, countLabel, MOST } = await server.ssrLoadModule("/src/lib/find.ts");
  const many = positions("ab ".repeat(5000), "ab");
  assert.equal(many.length, MOST);
  assert.equal(countLabel("ab", many.length, 0), "1 of 1000+");
  assert.equal(countLabel("ab", 12, 2), "3 of 12");
  assert.equal(countLabel("ab", 0, 0), "No results");
  assert.equal(countLabel("  ", 0, 0), "");
}));

test("a position maps back to the piece of text it is in", () => load(async (server) => {
  const { pieceAt } = await server.ssrLoadModule("/src/lib/find.ts");
  // Pieces start at 0, 5 and 9 (a separator sits at 8, between blocks).
  const starts = [0, 5, 9];
  assert.equal(pieceAt(starts, 0), 0);
  assert.equal(pieceAt(starts, 4), 0);
  assert.equal(pieceAt(starts, 5), 1);
  assert.equal(pieceAt(starts, 7), 1);
  assert.equal(pieceAt(starts, 9), 2);
  assert.equal(pieceAt(starts, 50), 2);
  assert.equal(pieceAt([0], 3), 0);
}));
