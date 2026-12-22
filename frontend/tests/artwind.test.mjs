// The wind in the OpenClose text art.
import assert from "node:assert/strict";
import test from "node:test";
import { createServer } from "vite";

test("the letters stay readable while light, leaves and stars move around them", async () => {
  const server = await createServer({ configFile: false, server: { middlewareMode: true, hmr: false, ws: false }, esbuild: { jsx: "automatic" }, optimizeDeps: { noDiscovery: true } });
  try {
    const { Wind, SKY, SIDE, LEVELS, shade } = await server.ssrLoadModule("/src/lib/artwind.ts");
    const { OPENCLOSE_ART: art } = await server.ssrLoadModule("/src/components/Home.tsx");
    const lines = art.split("\n"), ink = [...art].filter((c) => !/\s/.test(c)).length;
    const wind = new Wind(art);
    const changed = new Set();
    let before, leaves = 0, brightest = 0;
    for (let i = 0; i < 24 * 20; i++) {
      const { marks } = wind.frame(i / 24);
      const at = new Map();
      for (const m of marks) {
        assert.ok(m.x >= 0 && m.x < wind.cols && m.y >= 0 && m.y < wind.rows, "drew outside the picture");
        assert.ok(m.char?.length === 1 && m.level < LEVELS && /^rgb\((\d+),\1,\1\)$/.test(shade(m.level)), `${m.char} ${m.level}`);
        const key = m.x + "," + m.y;
        const letter = lines[m.y - SKY]?.[m.x - SIDE];
        // Nothing covers a stroke, and a stroke is never too dark to see.
        if (letter && letter !== " ") { assert.ok(!at.has(key)); assert.ok(m.level >= 4, "a stroke went dark"); brightest = Math.max(brightest, m.level); at.set(key, m.char); }
        else if (m.level >= 14 && m.y < wind.rows - 3) leaves++;
      }
      assert.equal(at.size, ink);
      if (before) for (const [k, c] of at) if (before.get(k) !== c) changed.add(k);
      before = at;
    }
    assert.ok(leaves / 480 > 14, "hardly any leaves: " + leaves / 480);
    assert.ok(changed.size > ink * 0.9, "the characters hardly change");
    assert.ok(brightest >= LEVELS - 3, "no gust reaches white: " + brightest);
  } finally { await server.close(); }
});
