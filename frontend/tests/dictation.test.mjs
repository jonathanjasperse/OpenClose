import { test } from "node:test";
import assert from "node:assert/strict";
import { createServer } from "vite";

test("voice prompts stay local and editable", async (t) => {
  const server = await createServer({ configFile: false, server: { middlewareMode: true, hmr: false }, optimizeDeps: { noDiscovery: true } });
  t.after(() => server.close());
  const { insertTranscript, encodeSamples, recordPrompt } = await server.ssrLoadModule("/src/lib/dictation.ts");

  assert.deepEqual(insertTranscript("", 0, 0, " hello "), { draft: "hello", caret: 5 });
  assert.deepEqual(insertTranscript("Check tests", 6, 6, "the"), { draft: "Check the tests", caret: 9 });
  assert.deepEqual(insertTranscript("Use Go.", 4, 6, "Rust"), { draft: "Use Rust.", caret: 8 });
  assert.deepEqual(insertTranscript("note:\n", 6, 6, "Hello"), { draft: "note:\nHello", caret: 11 });
  const data = new Float32Array([-2, -1, 0, 1, 2]);
  assert.deepEqual([...Buffer.from(encodeSamples(data), "base64")], [0,128,0,128,0,0,255,127,255,127]);

  // Exercise capture without touching a real input device.
  const mock = (name, value) => {
    const prior = Object.getOwnPropertyDescriptor(globalThis, name);
    Object.defineProperty(globalThis, name, { configurable: true, value });
    t.after(() => prior ? Object.defineProperty(globalThis, name, prior) : Reflect.deleteProperty(globalThis, name));
  };
  let released = false;
  const track = { stop() { released = true; } };
  const stream = { getTracks: () => [track] };
  const mediaDevices = { getUserMedia: async () => stream };
  mock("navigator", { mediaDevices });
  mock("window", { setTimeout, clearTimeout });
  mock("MediaRecorder", class {
    start() { this.state = "recording"; }
    stop() {
      this.state = "inactive";
      queueMicrotask(() => {
        this.ondataavailable({ data: new Blob(["test"]) });
        this.onstop();
      });
    }
  });
  mock("OfflineAudioContext", class {
    async decodeAudioData() {
      assert.ok(released, "microphone must be released before transcription");
      return { getChannelData: () => data };
    }
  });
  assert.equal(await recordPrompt(new AbortController().signal, (stop) => stop()), encodeSamples(data));

  released = false;
  const active = new AbortController();
  await assert.rejects(recordPrompt(active.signal, () => active.abort()));
  assert.ok(released);

  // The user left the chat while the microphone permission prompt was open.
  released = false;
  const late = new AbortController();
  const pending = recordPrompt(late.signal, () => assert.fail("should not record"));
  late.abort();
  await assert.rejects(pending);
  assert.ok(released);

  mediaDevices.getUserMedia = async () => { throw new DOMException("denied", "NotAllowedError"); };
  await assert.rejects(recordPrompt(new AbortController().signal), /Microphone access is off/);
});
