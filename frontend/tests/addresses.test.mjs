import assert from "node:assert/strict";
import test from "node:test";
import { isLocal, lastAddress } from "../src/lib/addresses.ts";

test("finds the address a dev server prints, through its colours", () => {
  assert.equal(lastAddress("  \x1b[32m➜\x1b[39m  Local:   \x1b[36mhttp://localhost:\x1b[1m5173\x1b[22m/\x1b[39m\r\n"), "http://localhost:5173/");
  assert.equal(lastAddress("Serving HTTP on 0.0.0.0 port 8000 (http://0.0.0.0:8000/) ...\n"), "http://localhost:8000/");
  assert.equal(lastAddress("ready on http://localhost:3000.\n"), "http://localhost:3000");
  assert.equal(lastAddress("a http://localhost:1/ then http://127.0.0.1:2/x \n"), "http://127.0.0.1:2/x");
});

test("waits for the rest of an address, and leaves other sites alone", () => {
  assert.equal(lastAddress("Local: http://localhost:51"), "");
  assert.equal(lastAddress("Docs: https://example.com/localhost \n"), "");
  assert.equal(isLocal("http://localhost.example.com/"), false);
  assert.equal(isLocal("http://app.localhost:3000/"), true);
});
