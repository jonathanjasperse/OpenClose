// The pictures of a chat, in the order they are shown.
import { test } from "node:test";
import assert from "node:assert/strict";
import { createServer } from "vite";

test("a chat's pictures are listed in the order they are shown, each one once", async () => {
  const server = await createServer({ configFile: false, server: { middlewareMode: true, hmr: false }, optimizeDeps: { noDiscovery: true } });
  try {
    const { chatPictures } = await server.ssrLoadModule("/src/lib/pictures.ts");
    const shot = (file, at, more) => ({ label: "", result: "", at, shot: { file, width: 1, height: 1, ...more } });
    const file = (id, kind = "image") => ({ id, kind, name: id + ".png" });
    const list = chatPictures([
      { content: "Look", attachments: [file("mine"), file("notes", "document")] },
      { content: "One two", actions: [shot("late", 5), { label: "read", result: "" }, shot("early", 2, { caption: "A page", name: "page.png" })], files: [file("made"), file("sheet", "sheet")] },
      { content: "Go on", auto: true, attachments: [file("hidden")] },
      { content: "Again", attachments: [file("mine")] },
      { content: "", actions: [shot("now")] }, // the reply being written
      undefined, // or none
    ]);
    assert.deepEqual(list.map((p) => p.id), ["mine", "early", "late", "made", "now"]);
    assert.deepEqual(list[1], { id: "early", name: "page.png", caption: "A page" });
  } finally { await server.close(); }
});
