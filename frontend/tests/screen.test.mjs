// Zooming and moving the picture of the computer's screen on the phone.
import assert from "node:assert/strict";
import test from "node:test";
import { createServer } from "vite";

const load = async (fn, file = "Screen.tsx") => {
  const server = await createServer({ configFile: false, server: { middlewareMode: true, hmr: false, ws: false }, esbuild: { jsx: "automatic" }, optimizeDeps: { noDiscovery: true } });
  try { await fn(await server.ssrLoadModule("/src/mobile/" + file)); } finally { await server.close(); }
};

test("the computer's screen zooms around the fingers and never leaves the view", async () => {
  globalThis.window ??= { addEventListener() {} };
  await load(({ hold, zoomAt }) => {
    const view = { w: 400, h: 700 }, pic = { w: 400, h: 250 };
    // Whole: centred, with room above and below.
    assert.deepEqual(hold({ x: 90, y: 0, scale: 1 }, view, pic), { x: 0, y: 225, scale: 1 });
    // The point under the fingers stays where it is.
    const s = zoomAt({ x: 0, y: 225, scale: 1 }, 2, 100, 300);
    assert.equal((100 - s.x) / s.scale, 100);
    assert.equal((300 - s.y) / s.scale, 75);
    // Dragged far past an edge, it stops at the edge.
    assert.equal(hold({ x: 999, y: 0, scale: 3 }, view, pic).x, 0);
    assert.equal(hold({ x: -9999, y: 0, scale: 3 }, view, pic).x, 400 - 1200);
    assert.equal(hold({ x: 0, y: 0, scale: 99 }, view, pic).scale, 6);
  });
});

test("touches land on the right spot of the computer's screen", async () => {
  await load(({ touched }) => {
    const pic = { w: 400, h: 250 };
    assert.deepEqual(touched({ x: 100, y: 350 }, { x: 0, y: 225, scale: 1 }, pic), { x: 0.25, y: 0.5, inside: true });
    assert.deepEqual(touched({ x: 0, y: 0 }, { x: -400, y: -125, scale: 2 }, pic), { x: 0.5, y: 0.25, inside: true });
    // Beside the picture nothing is clicked, and a drag stops at its edge.
    assert.deepEqual(touched({ x: 100, y: 10 }, { x: 0, y: 225, scale: 1 }, pic), { x: 0.25, y: 0, inside: false });
  });
});

test("typing sends what changed, whatever the phone's keyboard did", async () => {
  await load(({ typed }) => {
    const back = { do: "key", key: "Backspace" }, type = (text) => ({ do: "type", text });
    assert.deepEqual(typed("  ", "  h"), [type("h")]);
    assert.deepEqual(typed("  teh", "  the "), [back, back, type("he ")]);
    assert.deepEqual(typed("  ", " "), [back]);
    assert.deepEqual(typed("a", "a"), []);
    // An emoji is one key to delete, and is never cut in half.
    assert.deepEqual(typed("😀", ""), [back]);
    assert.deepEqual(typed("😀", "😁"), [back, type("😁")]);
    assert.deepEqual(typed("", "cv", ["Control"]), [{ do: "key", key: "c", mods: ["Control"] }, type("v")]);
    const long = "x".repeat(799) + "😀" + "y".repeat(900), parts = typed("", long);
    assert.equal(parts.map((p) => p.text).join(""), long);
    assert.ok(parts.every((p) => p.text.length <= 800 && p.text.isWellFormed()));
  }, "control.ts");
});

test("touches are sent in order, joined while waiting, and dropped when stale", async () => {
  await load(async ({ sender }) => {
    const sent = [], said = [];
    let done, now = 0;
    const act = sender((acts) => { sent.push(acts); return new Promise((ok, no) => { done = { ok, no }; }); }, (why) => said.push(why), () => now);
    const at = { on: 0, x: 0.5, y: 0.5 }, next = async (way = "ok", v) => { done[way](v); await new Promise((r) => setTimeout(r)); };
    act({ do: "down", ...at });
    act({ do: "move", ...at, x: 0.6 }, { do: "move", ...at, x: 0.7 }, { do: "up", ...at, x: 0.7 });
    act({ do: "scroll", ...at, dx: 0, dy: 2 }, { do: "scroll", ...at, dx: 0, dy: 99 }, { do: "type", text: "a" }, { do: "type", text: "b" });
    assert.equal(sent.length, 1);
    await next();
    assert.deepEqual(sent[1], [{ do: "move", ...at, x: 0.7 }, { do: "up", ...at, x: 0.7 }, { do: "scroll", ...at, dx: 0, dy: 100 }, { do: "type", text: "ab" }]);
    act({ do: "click", ...at });
    now = 9000; await next();
    assert.equal(sent.length, 2); assert.match(said[0], /slow/);
    act({ do: "click", ...at }); act({ do: "click", ...at });
    await next("no", new Error("It is locked."));
    assert.equal(sent.length, 3); assert.equal(said[1], "It is locked.");
    act({ do: "click", ...at });
    assert.equal(sent.length, 4);
  }, "control.ts");
});
