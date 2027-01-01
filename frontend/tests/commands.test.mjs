// The commands the Run button offers in coding replies.
import { test } from "node:test";
import assert from "node:assert/strict";
import { createServer } from "vite";

const server = await createServer({ configFile: false, server: { middlewareMode: true, hmr: false }, optimizeDeps: { noDiscovery: true } });
const { commandsIn } = await server.ssrLoadModule("/src/lib/commands.ts");
test.after(() => server.close());
const runs = (code, fence = "bash", windows = true) => commandsIn(code, fence, windows)?.map((c) => c.run) ?? null;

test("one command, as in a reply that ends with how to start it", () => {
  const code = '& "C:\\Users\\me\\dist\\Setup.exe"';
  assert.deepEqual(commandsIn(code, "powershell", true), [{ text: code, run: [code] }]);
  assert.deepEqual(runs("npm test"), [["npm test"]]);
  assert.deepEqual(runs("  npm run dev  \n"), [["npm run dev"]]);
});

test("a list to choose from gets one button each", () => {
  const list = commandsIn("npm run dev      # start it\nnpm run build    # build it\n\n# check it\nnpm test", "bash", true);
  assert.deepEqual(list, [
    { text: "npm run dev      # start it", run: ["npm run dev"] },
    { text: "npm run build    # build it", run: ["npm run build"] },
    { text: "# check it\nnpm test", run: ["npm test"] },
  ]);
  assert.equal(commandsIn("npm test\n# that's all", "bash", true)[0].text, "npm test\n# that's all");
});

test("commands that prepare for the next run together", () => {
  assert.deepEqual(runs("npm install\ncd frontend\nnpm install\nnpm start"), [["npm install"], ["cd frontend", "npm install", "npm start"]]);
  assert.deepEqual(runs("$env:PORT = 3000\nnpm start", "powershell"), [["$env:PORT = 3000", "npm start"]]);
  assert.deepEqual(runs("python -m venv .venv\n.venv\\Scripts\\activate\npip install -r requirements.txt", "powershell"),
    [["python -m venv .venv"], [".venv\\Scripts\\activate", "pip install -r requirements.txt"]]);
  assert.deepEqual(runs("cd build"), [["cd build"]]);
  // Nothing may follow a command left in the background.
  assert.deepEqual(runs("cd api\nnpm start &\nnpm test", "bash", false), [[]]);
});

test("a command over several lines runs as one", () => {
  assert.deepEqual(runs("docker run \\\n  -p 80:80 \\\n  web"), [["docker run -p 80:80 web"]]);
  assert.deepEqual(runs("docker run `\n  -p 80:80 `\n  web", "powershell"), [["docker run -p 80:80 web"]]);
  assert.deepEqual(runs("copy a ^\n  b", "cmd"), [["copy a b"]]);
  assert.deepEqual(runs("Get-ChildItem |\n  Sort-Object Length", "powershell"), [["Get-ChildItem | Sort-Object Length"]]);
  assert.deepEqual(runs("cd C:\\work\\\nnpm test", "powershell"), [["cd C:\\work\\", "npm test"]]);
  assert.equal(commandsIn("docker run \\\n  web", "bash", true)[0].text, "docker run \\\n  web");
  assert.equal(runs("docker run \\"), null);
});

test("the sign of a terminal is left out, and what one printed isn't run", () => {
  assert.deepEqual(commandsIn("$ npm install\n$ npm test", "console", true), [{ text: "npm install", run: ["npm install"] }, { text: "npm test", run: ["npm test"] }]);
  assert.deepEqual(runs("PS C:\\work> npm test", "powershell"), [["npm test"]]);
  assert.equal(runs("$ npm test\n12 passed", "console"), null);
  // A path before > is where output goes, not a sign.
  assert.deepEqual(runs("C:\\tools\\list.exe > out.txt", "cmd"), [["C:\\tools\\list.exe > out.txt"]]);
});

test("scripts get no button", () => {
  for (const code of [
    "#!/bin/bash\nnpm test",
    "if (Test-Path dist) {\n  Remove-Item dist\n}",
    "function go {\n  npm test\n}",
    "git commit -m \"one\ntwo\"",
    "cat <<EOF\nhi\nEOF",
    "$x = @'\nhi\n'@",
    "<# note #>\nnpm test",
    "# only a comment",
    "",
  ]) assert.equal(runs(code, "powershell"), null, code);
  assert.equal(runs("for f in *; do\n  echo $f\ndone", "bash", false), null);
  assert.deepEqual(runs("for f in *; do echo $f; done", "bash", false), [["for f in *; do echo $f; done"]]);
  assert.deepEqual(runs("echo \"it's # fine\" # yes", "bash", false), [["echo \"it's # fine\""]]);
});

test("hidden characters are never run", () => {
  for (const c of ["\u001b", "\u0007", "\u200b", "\u202e", "\u2066", "\ufeff", "\u00ad", "\u2028"]) {
    assert.equal(runs(`npm test${c} x`), null, c.codePointAt(0).toString(16));
  }
  assert.deepEqual(runs("npm\ttest"), [["npm  test"]]);
});

test("a blank to fill in can only be copied", () => {
  assert.deepEqual(runs("git clone <repository-url>\nnpm install"), [[], ["npm install"]]);
  assert.deepEqual(runs("cd <your-project>\nnpm install"), [[], ["npm install"]]);
  assert.deepEqual(runs("cd app\ngit checkout <branch>"), [[]]);
});

test("only shells this computer has", () => {
  assert.equal(runs("npm test", "powershell", false), null);
  assert.deepEqual(runs("npm test", "bash", false), [["npm test"]]);
  for (const fence of ["", "js", "text", "json", "dockerfile"]) assert.equal(runs("npm test", fence), null);
});

test("a block still being written keeps its shape", () => {
  const half = commandsIn('npm install\ngit commit -m "Fi', "bash", true, true);
  assert.deepEqual(half, [{ text: "npm install", run: ["npm install"] }, { text: 'git commit -m "Fi', run: [] }]);
  assert.deepEqual(commandsIn("docker run \\\n", "bash", true, true), null);
  assert.deepEqual(commandsIn("docker run \\", "bash", true, true), [{ text: "docker run \\", run: [] }]);
});

test("the buttons a block of code gets", async () => {
  const { codeBlock } = await server.ssrLoadModule("/src/lib/codeblock.ts");
  const code = "cd app\nnpm start";
  const coding = codeBlock(code, "bash", "run", false);
  assert.match(coding, /^<div class="commands"><pre><code class="hljs">/);
  assert.deepEqual(coding.match(/data-run="[^"]*"/g), ['data-run="[&quot;cd app&quot;,&quot;npm start&quot;]"']);
  assert.equal(codeBlock("npm start\nnpm test", "bash", "run", false).match(/data-run/g).length, 2);
  // A chat has no terminal, and the phone keeps the button it had.
  assert.doesNotMatch(codeBlock(code, "bash", "icons", false), /data-run|commands/);
  assert.match(codeBlock(code, "bash", "word", false), /^<pre><button class="copy-code" data-copy="1">Copy<svg.*<\/svg><\/button><code/);
  // On the phone the computer's system counts, not the phone's.
  const phone = codeBlock(code, "bash", "word-run", false);
  assert.match(phone, /^<pre><span class="code-words"><button class="copy-code" data-copy="1">Copy.*data-run="\[&quot;cd app&quot;,&quot;npm start&quot;\]"/);
  assert.doesNotMatch(codeBlock("Get-Date", "powershell", "word-run", false), /data-run/);
  assert.match(codeBlock("Get-Date", "powershell", "word-run-windows", false), /data-run="\[&quot;Get-Date&quot;\]"/);
  assert.doesNotMatch(codeBlock("npm start", "bash", "word-run-windows", true), /data-run/);
  assert.match(codeBlock("npm()", "js", "word-run-windows", false), /^<pre><button class="copy-code" data-copy="1">/);
  // Nothing half written can be run, but it has its shape already.
  const half = codeBlock("rm -rf ./buil", "bash", "run", true);
  assert.match(half, /^<div class="commands"><pre>/);
  assert.doesNotMatch(half, /data-run/);
  assert.doesNotMatch(codeBlock("npm()", "js", "run", false), /data-run/);
  // The text can't break out of the button.
  assert.match(codeBlock(`echo '"><img src=x>'`, "bash", "run", false), /data-run="\[&quot;echo '\\&quot;&gt;&lt;img src=x&gt;'&quot;\]"/);
});

test("how a command of the AI's ended", async () => {
  const { ended } = await server.ssrLoadModule("/src/lib/commands.ts");
  const say = (state, code, seconds) => ended({ state, code, seconds });
  assert.equal(say("done", 0, 3.24), "Finished in 3.2 s");
  assert.equal(say("done", 1, 125.9), "Failed with exit code 1 after 2 min 5 s");
  assert.equal(say("stopped", 0, 4), "Stopped after 4.0 s");
  assert.equal(say("closed", 0, 61), "Closed after 1 min 1 s");
});
