import test from "node:test";
import assert from "node:assert/strict";
import { putOff, showNotice } from "../src/lib/update.ts";

function store() {
  const kept = {};
  return { getItem: (k) => kept[k] ?? null, setItem: (k, v) => { kept[k] = v; } };
}
const day = 86400e3, now = 1e12;

test("a newer version is shown until it is put off, and again three days later", () => {
  const s = store(), u = { version: "1.4.0", state: "available" };
  assert.equal(showNotice(undefined, s, now), false);
  assert.equal(showNotice({ version: "", state: "" }, s, now), false);
  assert.equal(showNotice(u, s, now), true);
  putOff(u, s, now);
  assert.equal(showNotice(u, s, now + 2 * day), false);
  assert.equal(showNotice(u, s, now + 3 * day), true);
  assert.equal(showNotice(u, s, now - 400 * day), true, "the clock was set back");
});

test("putting one version off doesn't hide the next, or a download", () => {
  const s = store();
  putOff({ version: "1.4.0", state: "available" }, s, now);
  assert.equal(showNotice({ version: "1.4.1", state: "available" }, s, now), true);
  assert.equal(showNotice({ version: "1.4.0", state: "downloading" }, s, now), true);
  assert.equal(showNotice({ version: "1.4.0", state: "ready" }, s, now), false);
});

test("a damaged note doesn't hide it", () => {
  const s = store();
  s.setItem("updateLater", "{");
  assert.equal(showNotice({ version: "1.4.0", state: "available" }, s, now), true);
});
