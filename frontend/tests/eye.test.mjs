import { test } from "node:test";
import assert from "node:assert/strict";
import { createServer } from "vite";

test("the agent's eye fires from its rim in every direction", async () => {
  const server = await createServer({ configFile: false, server: { middlewareMode: true, hmr: false }, optimizeDeps: { noDiscovery: true } });
  try {
    const { beams } = await server.ssrLoadModule("/src/components/AgentMark.tsx");
    for (let again = 0; again < 50; again++) {
      const angles = beams().map((b) => {
        // Nothing is drawn inside the eye, which would look like a pupil.
        assert.ok(((b.x1 - 12) / 6.5) ** 2 + ((b.y1 - 12) / 3.4) ** 2 > 1);
        assert.ok(Math.hypot(b.x2 - 12, b.y2 - 12) > 200);
        return Math.atan2(b.y2 - 12, b.x2 - 12);
      }).sort((a, b) => a - b);
      const gaps = angles.map((a, i) => (i ? a - angles[i - 1] : a + 2 * Math.PI - angles.at(-1)));
      assert.ok(Math.max(...gaps) < Math.PI / 5, "a direction without a beam");
    }
  } finally { await server.close(); }
});
