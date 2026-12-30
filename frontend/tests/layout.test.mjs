// Where chats, terminals and the browser go when they sit side by side.
import assert from "node:assert/strict";
import { test } from "node:test";
import { createServer } from "vite";

const server = await createServer({ configFile: false, server: { middlewareMode: true, hmr: false }, optimizeDeps: { noDiscovery: true } });
const { add, addTool, itemsOf, leaf, leafOf, move, place, remove, resize, show, sidesAt } = await server.ssrLoadModule("/src/lib/layout.ts");
test.after(() => server.close());

const box = { x: 0, y: 0, w: 1000, h: 650 };
const all = () => true, chats = (i) => i.startsWith("chat:");
const tools = () => { let t = addTool(leaf("chat:1"), "browser", 0.4); t = addTool(t, "term:1", 0.4); return t; };

test("a panel sits on the right and keeps its tabs together", () => {
  const { tiles, grips } = place(tools(), box, all);
  assert.deepEqual(tiles.map((t) => [t.items, t.active, t.box.x, t.box.w]), [[["chat:1"], "chat:1", 0, 600], [["browser", "term:1"], "term:1", 600, 400]]);
  assert.equal(grips.length, 1);
});

test("what is hidden gives its room away and gets it back", () => {
  const t = tools();
  assert.deepEqual(place(t, box, chats).tiles.map((x) => x.box), [box]);
  assert.equal(place(t, box, chats).grips.length, 0);
  assert.equal(place(t, box, all).tiles[1].box.w, 400);
});

test("a second chat goes beside the first, with room for both", () => {
  const t = add(tools(), "chat:2", "chat:1", "right");
  const { tiles } = place(t, { ...box, w: 1012 }, all);
  assert.deepEqual(tiles.map((x) => x.active), ["chat:1", "chat:2", "term:1"]);
  for (const x of tiles) assert.ok(x.box.w >= (x.active.startsWith("chat") ? 360 : 280), `${x.active} ${x.box.w}`);
  assert.equal(tiles.reduce((n, x) => n + x.box.w, 0), 1012);
});

test("tabs can be split off and joined again", () => {
  let t = move(tools(), "term:1", "browser", "bottom");
  assert.deepEqual(place(t, box, all).tiles.map((x) => [x.active, x.box.y]), [["chat:1", 0], ["browser", 0], ["term:1", 325]]);
  t = move(t, "term:1", "browser", "middle");
  assert.deepEqual(leafOf(t, "browser").items, ["browser", "term:1"]);
  // Onto its own place: nothing changes, or it splits off from its tabs.
  assert.deepEqual(move(t, "chat:1", "chat:1", "left"), t);
  assert.deepEqual(itemsOf(move(t, "browser", "browser", "top")), ["chat:1", "browser", "term:1"]);
});

test("taking things out closes the gap", () => {
  let t = add(tools(), "chat:2", "chat:1", "left");
  t = remove(t, "chat:1");
  assert.deepEqual(itemsOf(t), ["chat:2", "browser", "term:1"]);
  assert.equal(leafOf(remove(t, "term:1"), "browser").active, "browser");
  assert.equal(remove(leaf("chat:1"), "chat:1"), null);
  assert.equal(show(t, "browser").b.active, "browser");
});

test("a line can be dragged, but not past the least room", () => {
  const t = resize(tools(), "", 0.2);
  assert.equal(place(t, box, all).tiles[0].box.w, 360);
  assert.equal(place(resize(t, "", 0.65), box, all).tiles[0].box.w, 650);
  const small = place(tools(), { ...box, w: 320 }, all).tiles;
  assert.equal(small[0].box.w + small[1].box.w, 320);
});

test("the nearest side is where a drop goes", () => {
  assert.equal(sidesAt(box, 30, 300, false)[0], "left");
  assert.equal(sidesAt(box, 700, 330, false)[0], "right");
  assert.equal(sidesAt(box, 500, 20, true)[0], "top");
  assert.equal(sidesAt(box, 500, 325, true)[0], "middle");
});
