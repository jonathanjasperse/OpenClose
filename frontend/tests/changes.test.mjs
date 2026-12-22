// The changed-files card and diff view, rendered with no webview or native bridge.
import { test } from "node:test";
import assert from "node:assert/strict";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

const load = async (fn) => {
  const server = await createServer({ configFile: false, server: { middlewareMode: true, hmr: false }, esbuild: { jsx: "automatic" }, optimizeDeps: { noDiscovery: true } });
  try { await fn(server); } finally { await server.close(); }
};

const edit = { path: "src/app.go", kind: "edit", added: 1, removed: 1, diff: "@@ -4,3 +4,3 @@\n a\n-old\n+new\n" };
const create = { path: "notes.md", kind: "create", added: 2, removed: 0, diff: "@@ -1,0 +1,2 @@\n+one\n+two\n" };

test("changes group by file and summarize in plain words", () => load(async (server) => {
  const { groupChanges, diffRows } = await server.ssrLoadModule("/src/lib/changes.ts");
  const later = { ...edit, added: 3, removed: 0 };
  const files = groupChanges([{ label: "read", result: "" }, { change: edit }, { change: create }, { change: later }]);
  assert.deepEqual(files.map((f) => [f.path, f.kind, f.added, f.removed, f.changes.length]),
    [["src/app.go", "edit", 4, 1, 2], ["notes.md", "create", 2, 0, 1]]);
  // Created then edited stays new and counts what it holds now; removing wins.
  const grown = groupChanges([{ change: create }, { change: { ...edit, path: "notes.md", added: 2, removed: 1 } }])[0];
  assert.deepEqual([grown.kind, grown.added, grown.removed], ["create", 3, 0]);
  assert.equal(groupChanges([{ change: edit }, { change: { ...edit, kind: "delete" } }])[0].kind, "delete");

  // Hunk headers number the lines; skipped lines become a gap.
  const rows = diffRows(edit.diff + "@@ -20,1 +20,2 @@\n z\n+added\n");
  assert.deepEqual(rows.map((r) => r.gap ? "gap" : `${r.kind}:${r.old ?? ""}:${r.now ?? ""}:${r.text}`),
    ["gap", "ctx:4:4:a", "del:5::old", "add::5:new", "gap", "ctx:20:20:z", "add::21:added"]);
  assert.equal(diffRows(create.diff)[0].gap, undefined, "a new file starts without a gap");

  const { Changes } = await server.ssrLoadModule("/src/components/Changes.tsx");
  const card = renderToStaticMarkup(createElement(Changes, { actions: [{ change: edit }, { change: create }] }));
  assert.match(card, /Edited 1 file, created 1 file/);
  assert.match(card, /<span class="dir">src\/<\/span><span class="name">app.go<\/span>/);
  assert.match(card, /New<\/span>/);
  assert.match(card, /class="plus">\+3<\/span><span class="minus">−1/, "totals across files");
  assert.match(card, /Show changes/);
  assert.equal(renderToStaticMarkup(createElement(Changes, { actions: [{ label: "read", result: "" }] })), "");
}));

test("coding replies show changed files and reviews show the diff", () => load(async (server) => {
  const { ChatView } = await server.ssrLoadModule("/src/components/ChatView.tsx");
  const saved = renderToStaticMarkup(createElement(ChatView, {
    // No reply text: the markdown sanitizer needs a real browser.
    chat: { id: "c", coding: true, messages: [{ id: "a", role: "assistant", content: "", actions: [{ label: "edit_file 1/src/app.go", result: "Saved", change: edit }] }] },
    showThinking: false,
  }));
  assert.match(saved, /class="msg assistant.*class="reply-details".*1 project action.*class="changes".*Edited 1 file/s);
  assert.doesNotMatch(saved, /Before|After/, "the raw before and after text is gone");

  const live = { assistantId: "b", thinking: "", content: "", status: "", sources: [], actions: [],
    approval: { type: "approval", requestId: "r", text: "create_file 1/notes.md", detail: "one\ntwo", change: create } };
  const review = renderToStaticMarkup(createElement(ChatView, { chat: { id: "c", coding: true, messages: [] }, live, showThinking: false }));
  assert.match(review, /Create this file\?.*notes.md.*class="diff create hljs".*one.*two.*Allow once/s);
  assert.doesNotMatch(review, /create_file 1\/notes.md/);

  // Commands have no file change, so they keep the plain description.
  const command = { ...live, approval: { type: "approval", requestId: "r", text: "run_command 1 · go test", detail: "Run in image\ngo test" } };
  assert.match(renderToStaticMarkup(createElement(ChatView, { chat: { id: "c", coding: true, messages: [] }, live: command, showThinking: false })),
    /run_command 1 · go test.*<pre>Run in image\ngo test<\/pre>/s);
}));
