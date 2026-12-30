import { test } from "node:test";
import assert from "node:assert/strict";
import { createServer } from "vite";

test("phone restores approvals, streams words and ignores a late finish from an older turn", async () => {
  const server = await createServer({configFile:false, server:{middlewareMode:true, hmr:false}, optimizeDeps:{noDiscovery:true}});
  // The Android port stays disconnected. Exercise only the incoming event logic.
  globalThis.window = { addEventListener() {} };
  try {
    const { apply } = await server.ssrLoadModule("/src/mobile/bridge.ts");
    const event = {chatId:"code", messageId:"new"};
    const approval = {...event, type:"approval", requestId:"a"};
    const restored = apply({old:{}}, {type:"sync", active:{
      code:{id:"new", content:"", approval},
      other:{id:"other", content:"Reading"}
    }});
    assert.equal(restored.old, undefined);
    assert.equal(apply(restored, {type:"refresh", chatId:"code"}), restored);
    assert.equal(restored.code.approval.requestId, "a");
    let feed = apply(restored, {...event, type:"resolved", text:"Allowed"});
    assert.equal(feed.code.approval, undefined);
    for (const text of ["Hello", " world"]) feed = apply(feed, {...event, type:"content", text});
    assert.equal(feed.code.content, "Hello world");
    assert.equal(restored.code.content, "");
    assert.equal(apply(feed, {...event, type:"done", messageId:"old"}), feed);
    assert.deepEqual(apply(feed, {...event, type:"done"}), {other:restored.other});
  } finally {
    delete globalThis.window;
    await server.close();
  }
});

test("only a finished reply is read out by itself", async () => {
  const server = await createServer({configFile:false, server:{middlewareMode:true, hmr:false}, optimizeDeps:{noDiscovery:true}});
  try {
    const { readsItself } = await server.ssrLoadModule("/src/mobile/spoken.ts");
    const reply = {role:"assistant", content:"All done."};
    assert.equal(readsItself(reply), true);
    assert.equal(readsItself({...reply, notice:"The reply was cut short because it got very long."}), true);
    for (const m of [undefined, {...reply, role:"user"}, {...reply, content:" "}, {...reply, error:"It failed."}, {...reply, notice:"Stopped."}])
      assert.equal(readsItself(m), false);
  } finally {
    await server.close();
  }
});

test("the code editor never loses what was typed when the file changes on the computer", async () => {
  const server = await createServer({configFile:false, server:{middlewareMode:true, hmr:false}, optimizeDeps:{noDiscovery:true}});
  try {
    const { opened, unsaved, conflict, reference } = await server.ssrLoadModule("/src/mobile/tabs.ts");
    const tab = opened("src/a.ts", {kind:"text", text:"one", version:"1"});
    assert.equal(unsaved(tab), false);
    assert.equal(conflict(tab, "1"), tab);
    assert.equal(conflict(tab, "2").outside, undefined); // it is loaded again instead
    assert.equal(conflict(tab, "").outside, "gone");
    const typed = {...tab, text:"two"};
    assert.equal(unsaved(typed), true);
    const both = conflict(typed, "2");
    assert.equal(both.outside, "changed");
    assert.equal(both.text, "two");
    assert.equal(conflict(both, "1").outside, undefined); // put back on the computer
    assert.equal(unsaved(opened("a.png", {kind:"picture", version:"1"})), false);
    assert.equal(reference("src/a.ts", 3, ""), "In `src/a.ts`, line 3:\n");
    assert.match(reference("src/a.ts", 3, "let a;\n"), /line 3:\n```\nlet a;\n```\n$/);
  } finally {
    await server.close();
  }
});
