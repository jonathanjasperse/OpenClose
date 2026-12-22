// Reply screenshots keep their place in the text, and coding starts ready to
// work, with no webview or native bridge.
import { test } from "node:test";
import assert from "node:assert/strict";
import { createServer } from "vite";

const load = async (fn) => {
  const server = await createServer({ configFile: false, server: { middlewareMode: true, hmr: false }, optimizeDeps: { noDiscovery: true } });
  try { await fn(server); } finally { await server.close(); }
};

const shot = (file, at) => ({
  label: "send_screenshot", result: "Sent",
  shot: { file, width: 100, height: 50 },
  ...(at === undefined ? {} : { at }),
});

test("screenshots stay between the words written before and after them", () => load(async (server) => {
  const { replyParts } = await server.ssrLoadModule("/src/lib/reply.ts");
  const before = "Here's how it looks:\n";
  const a = shot("a", Array.from(before).length);
  assert.deepEqual(replyParts(before + "\n\nYou can see the button.", [a]), [
    { text: before },
    { shots: [a] },
    { text: "\n\nYou can see the button." },
  ]);

  // Positions count whole characters and two shots at the same place stay together.
  const unicode = "Looks good 😀\n";
  const at = Array.from(unicode).length;
  const first = shot("first", at), second = shot("second", at), third = shot("third", at);
  assert.deepEqual(replyParts(unicode + "Done.", [first, second, third]), [
    { text: unicode },
    { shots: [first, second, third] },
    { text: "Done." },
  ]);

  // Older replies have no position: their pictures stay at the start, as before.
  assert.deepEqual(replyParts("Hello", [shot("old")]), [{ shots: [shot("old")] }, { text: "Hello" }]);
  assert.deepEqual(replyParts("Hello", [shot("end", 999)]), [{ text: "Hello" }, { shots: [shot("end", 999)] }]);
  assert.deepEqual(replyParts("Just words.", []), [{ text: "Just words." }]);
}));

test("both modes start with thinking off and keep their own permissions", () => load(async (server) => {
  const { chatDefaults, codingDefaults, defaultMode } = await server.ssrLoadModule("/src/lib/mode.ts");
  assert.deepEqual(codingDefaults, { coding: true, folders: [], permission: "yolo", effort: "off" });
  assert.deepEqual(defaultMode(true, ["project"]), { coding: true, folders: ["project"], permission: "yolo", effort: "off" });
  assert.equal(chatDefaults.permission, "ask");
  assert.equal(chatDefaults.effort, "off");
  assert.equal(defaultMode(false).effort, "off");
  assert.equal(defaultMode(false).permission, "ask");
}));
