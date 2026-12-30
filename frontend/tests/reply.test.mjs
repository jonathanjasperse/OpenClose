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

test("every mode starts with thinking off and keeps its own permissions", () => load(async (server) => {
  const { agentDefaults, chatDefaults, codingDefaults, defaultMode, kindOf } = await server.ssrLoadModule("/src/lib/mode.ts");
  assert.deepEqual(codingDefaults, { coding: true, folders: [], permission: "yolo", effort: "off" });
  assert.deepEqual(defaultMode("coding", ["project"]), { coding: true, folders: ["project"], permission: "yolo", effort: "off" });
  assert.equal(chatDefaults.permission, "ask");
  assert.equal(chatDefaults.effort, "off");
  assert.deepEqual(defaultMode("chat"), chatDefaults);
  assert.deepEqual(defaultMode("agent"), agentDefaults);
  assert.equal(agentDefaults.effort, "off");
  assert.ok(!agentDefaults.goal); // it stops after a reply unless it is told to go on
  for (const kind of ["chat", "coding", "agent"]) assert.equal(kindOf(defaultMode(kind)), kind);
  assert.equal(kindOf({}), "chat"); // chats from before agent mode
}));

test("a goal says where it stands and what the agent asks for has its own buttons", () => load(async (server) => {
  const { agentAnswers, goalLine, goalOn } = await server.ssrLoadModule("/src/lib/goal.ts");
  const goal = (state, more) => ({ text: "Watch the ferry", state, next: new Date().toISOString(), ...more });
  assert.match(goalLine(goal("waiting")), /^Looks again at \d/);
  assert.match(goalLine(goal("waiting", { next: new Date(Date.now() + 864e5).toISOString() })), /^Looks again tomorrow at \d/);
  assert.equal(goalLine(goal("asking")), "Waiting for your answer");
  assert.equal(goalLine(goal("paused", { note: "Stopped after 40 tries" })), "Stopped after 40 tries");
  assert.equal(goalLine(goal("paused")), "Paused");
  assert.ok(goalOn(goal("paused")));
  assert.ok(!goalOn(goal("done")) && !goalOn(undefined));
  assert.deepEqual(agentAnswers("Let the AI use Email Studio?"), ["Don't allow", "Allow in this chat"]);
  assert.deepEqual(agentAnswers("Send this email?"), ["Don't send", "Send"]);
  assert.deepEqual(agentAnswers("Save this contact?"), ["Don't save", "Save"]);
}));
