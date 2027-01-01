// A block of code in a reply, with the buttons at its top right.
import { commandsIn } from "./commands";
import { escapeHTML, highlight, highlightGuess, languageOfFence } from "./highlight";

/** What those are: the word Copy with its icon, as on the phone; icons, as in the app; or
 *  icons with one that runs a command, as in coding mode. The phone has words for that
 *  too, and says whether the computer that runs the command has Windows. */
export type CodeButtons = "word" | "icons" | "run" | "word-run" | "word-run-windows";

const icon = (paths: string) => `<svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">${paths}</svg>`;
const PLAY = icon('<path d="M7 5v14l11-7Z"/>');
const COPY = icon('<rect x="9" y="9" width="12" height="12" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>');
/** Shown in place of the copy icon for a moment once the code is copied. */
export const COPIED = icon('<path d="M20 6 9 17l-5-5"/>');

/** The phone's button, and what it says for a moment once the code is copied. */
export const COPY_WORD = `Copy${COPY}`;
export const COPIED_WORD = `Copied${COPIED}`;

const copyButton = `<button class="code-btn" data-copy="1" title="Copy" aria-label="Copy">${COPY}</button>`;
const runButton = (run: string[]) => `<button class="code-btn" data-run="${escapeHTML(JSON.stringify(run))}"`
  + ` title="Run in your terminal. Undo doesn't cover what it does." aria-label="Run in your terminal">${PLAY}</button>`;
const runWord = (run: string[]) => `<button class="copy-code" data-run="${escapeHTML(JSON.stringify(run))}" aria-label="Run on your computer">Run${PLAY}</button>`;
const tools = (html: string) => `<span class="code-tools">${html}</span>`;

const windows = /Win/.test(globalThis.navigator?.platform ?? "");

/** The block as HTML. `unfinished` says the AI is still writing it: nothing
 *  half written can be run. */
export function codeBlock(text: string, lang: string, buttons: CodeButtons, unfinished: boolean): string {
  const known = languageOfFence(lang);
  const words = buttons.startsWith("word");
  const commands = buttons === "run" ? commandsIn(text, lang, windows, unfinished)
    : buttons === "word-run" || buttons === "word-run-windows" ? commandsIn(text, lang, buttons === "word-run-windows", unfinished) : null;
  if (commands && words) {
    return commands.map((c) => `<pre><span class="code-words"><button class="copy-code" data-copy="1">${COPY_WORD}</button>${c.run.length && !unfinished ? runWord(c.run) : ""}</span>`
      + `<code class="hljs">${highlight(c.text, known || "bash")}</code></pre>`).join("");
  }
  if (commands) {
    return `<div class="commands">${commands.map((c) => `<pre><code class="hljs">${highlight(c.text, known || "bash")}</code>`
      + tools((c.run.length && !unfinished ? runButton(c.run) : "") + copyButton) + "</pre>").join("")}</div>`;
  }
  // Coloured by the language the fence names, or by a confident guess.
  const body = known ? highlight(text, known) : text.length <= 4000 ? highlightGuess(text) : "";
  const code = `<code class="hljs">${body || escapeHTML(text)}</code>`;
  if (words) return `<pre><button class="copy-code" data-copy="1">${COPY_WORD}</button>${code}</pre>`;
  return `<pre>${code}${tools(copyButton)}</pre>`;
}
