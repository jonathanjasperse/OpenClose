// The context slider's stops and the home screen ideas, with no webview or
// native bridge. (The dialog itself opens in a portal, so it is checked in the app.)
import { test } from "node:test";
import assert from "node:assert/strict";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

const load = async (fn) => {
  const server = await createServer({ configFile: false, server: { middlewareMode: true, hmr: false }, esbuild: { jsx: "automatic" }, optimizeDeps: { noDiscovery: true } });
  try { await fn(server); } finally { await server.close(); }
};

test("context slider moves finely, spaced by doublings", () => load(async (server) => {
  const { lengthAt, positionOf, shortLength, SLIDER_STEPS } = await server.ssrLoadModule("/src/lib/modelOptions.ts");
  const max = 1048576;
  assert.equal(lengthAt(0, max), 4096);
  assert.equal(lengthAt(SLIDER_STEPS, max), max);
  // Each doubling takes the same share of the track: 64K sits halfway to 1M.
  assert.equal(lengthAt(SLIDER_STEPS / 2, max), 65536);
  assert.equal(positionOf(65536, max), SLIDER_STEPS / 2);
  // Every position between is a whole number of 1,024s and never goes backwards.
  let last = 0, distinct = new Set();
  for (let p = 0; p <= SLIDER_STEPS; p++) {
    const n = lengthAt(p, max);
    assert.ok(n >= last && n % 1024 === 0, `position ${p} gave ${n}`);
    last = n;
    distinct.add(n);
  }
  assert.ok(distinct.size > 400, `only ${distinct.size} lengths`); // was 9 stops before
  // Between 16K and 32K there are many choices, not just the two ends.
  const between = [...distinct].filter((n) => n > 16384 && n < 32768);
  assert.ok(between.length >= 10, `only ${between.length} between 16K and 32K`);
  // Near a doubling it catches on the exact value.
  assert.equal(lengthAt(positionOf(32768, max) + 1, max), 32768);
  // A saved length maps back to (about) itself.
  for (const n of [4096, 20480, 50176, 131072, 700416]) {
    assert.ok(Math.abs(lengthAt(positionOf(n, max), max) - n) / n < 0.01, `${n}`);
  }
  // A small model's limit that is not a doubling.
  assert.equal(lengthAt(SLIDER_STEPS, 40960), 40960);
  assert.equal(positionOf(999999, 40960), SLIDER_STEPS);
  assert.deepEqual([4096, 131072, 40960, 1048576].map(shortLength), ["4K", "128K", "40K", "1M"]);
}));

test("home screen offers the spreadsheet and research ideas only", () => load(async (server) => {
  const { Home, SUGGESTIONS } = await server.ssrLoadModule("/src/components/Home.tsx");
  assert.deepEqual(SUGGESTIONS.map((s) => s.title), ["Make a spreadsheet", "Research a topic"]);
  const html = renderToStaticMarkup(createElement(Home, { greeting: "Hello", onPick() {}, children: null }));
  assert.doesNotMatch(html, /Summarize/);
  // The greeting glints; the lit copy is hidden from screen readers.
  assert.match(html, /<h1><span class="glint">Hello<span class="glint-light" aria-hidden="true">Hello<\/span><\/span><\/h1>/);
}));
