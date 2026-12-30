// Render the actual components with no webview or native bridge.
import { test } from "node:test";
import assert from "node:assert/strict";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

test("title bar owns coding mode and composer owns effort and usage", async () => {
  const server = await createServer({ configFile: false, server: { middlewareMode: true, hmr: false }, esbuild: { jsx: "automatic" }, optimizeDeps: { noDiscovery: true } });
  try {
    const { TitleBar } = await server.ssrLoadModule("/src/components/TitleBar.tsx");
    const { Composer } = await server.ssrLoadModule("/src/components/Composer.tsx");
    const mode = { coding: true, folders: ["test"], permission: "ask", effort: "high" };
    const title = renderToStaticMarkup(createElement(TitleBar, { mode, platform: "windows", title: "Example" }));
    assert.match(title, /title-tools.*Show or hide the sidebar.*aria-label="Coding".*aria-pressed="true".*Example/);
    // One sliding square under the chosen side, rather than per-button highlights.
    assert.match(title, /class="seg modes" data-on="coding" role="group"[^>]*><span class="modes-thumb" aria-hidden="true"><\/span>/);
    const props = { mode, projects: [{ id: "test", name: "Sample" }], models: [{ installed: true, model: { id: "model" } }], remote: [], modelId: "model",
      draft: "", queue: [], pending: [], skills: [{ id: "s", name: "Weekly report" }], chosen: ["s"], usage: { used: 2048, max: 8192 }, progress: 40 };
    const { defaultMode } = await server.ssrLoadModule("/src/lib/mode.ts");
    for (const coding of [false, true]) {
      const initial = renderToStaticMarkup(createElement(Composer, { ...props, mode: defaultMode(coding ? "coding" : "chat") }));
      assert.match(initial, /aria-label="Thinking: Off"/);
    }
    const box = renderToStaticMarkup(createElement(Composer, props));
    assert.match(box, /aria-label="Dictate a prompt"/);
    assert.doesNotMatch(box, /Conversation mode|type="range"/);
    // The switch for the AI's own searches, which is on unless it was turned off.
    assert.match(box, /class="tool-btn " aria-label="Web search"/);
    assert.match(renderToStaticMarkup(createElement(Composer, { ...props, web: true })), /class="tool-btn on" aria-pressed="true" aria-label="Web search"/);
    // A custom button (native dropdowns paint badly in the app window).
    assert.match(box, /<button class="model-btn picker-btn effort set" aria-label="Thinking: High" aria-haspopup="menu" aria-expanded="false">/);
    assert.match(box, /Sample.*aria-label="Coding permissions: Ask before changes".*Ask before changes/);
    assert.doesNotMatch(box, /<select/);
    assert.match(box, /Weekly report/);
    assert.match(box, /Context 25%.*Compacting.*40%/);
    const regular = renderToStaticMarkup(createElement(Composer, { ...props, mode: { ...mode, coding: false } }));
    for (const markup of [box, regular]) {
      const toolbar = markup.split('class="composer-row">')[1];
      // Dictate comes first, then Add.
      const [first, second] = toolbar.match(/<button[^>]*>/g);
      assert.match(first, /aria-label="Dictate a prompt"/);
      assert.match(second, /aria-label="Add"/);
      assert.match(toolbar, /class="model-controls"><button class="model-btn picker-btn[^"]*".*?<\/button><button class="model-btn"/);
    }
    assert.match(regular, /Web search/);
    assert.match(regular, /aria-label="Dictate a prompt"/);
    assert.doesNotMatch(regular, /Coding permissions/);
  } finally {
    await server.close();
  }
});
test("coding replies keep thinking behind a single Working disclosure", async () => {
  const server = await createServer({ configFile: false, server: { middlewareMode: true, hmr: false }, esbuild: { jsx: "automatic" }, optimizeDeps: { noDiscovery: true } });
  try {
    const { ChatView } = await server.ssrLoadModule("/src/components/ChatView.tsx");
    const { ThoughtCard } = await server.ssrLoadModule("/src/components/Thinking.tsx");
    const live = { assistantId: "a", thinking: "details", content: "", status: "", sources: [] };
    const render = (props = {}) => renderToStaticMarkup(createElement(ChatView, {
      chat: { id: "c", coding: true, messages: [] }, live, showThinking: true, ...props,
    }));
    const working = render();
    assert.match(working, /working-toggle" aria-expanded="false".*orbit.*Working.*<svg/);
    assert.doesNotMatch(working, /thought-body|class="thought |Thinking|details/);
    assert.equal(working.match(/class="orbit"/g)?.length, 1);
    for (const props of [{ live: { ...live, thinking: "" } }, { showThinking: false }]) {
      assert.match(render(props), /orbit.*Working/);
      assert.doesNotMatch(render(props), /working-toggle|thought-body/);
    }
    const expanded = renderToStaticMarkup(createElement(ThoughtCard, { coding: true, active: true, text: "details", defaultOpen: true }));
    assert.match(expanded, /aria-expanded="true".*Working.*thought-body/);
    const saved = render({ live: undefined, chat: { coding: true, id: "c", messages: [
      { id: "a", role: "assistant", thinking: "details", thinkingSec: 3 },
    ] } });
    assert.match(saved, /aria-expanded="false".*Worked for 3s/);
    assert.doesNotMatch(saved, /thought-body|orbit/);
    const chat = render({ chat: { id: "c", messages: [] } });
    assert.match(chat, /Thinking.*thought-body/);
  } finally {
    await server.close();
  }
});
