// The commands in coding mode: those the AI ran itself, and those in its
// replies, for the Run button. Each of those gets a button of its own, because
// a block often lists several to choose from. What runs has to be just what is
// shown, so only plain commands get one: a script, or a block that shows
// output too, is left as it is.
import type { AICommand } from "./types";

/** How a command of the AI's ended. */
export function ended({ state, code, seconds: s }: AICommand): string {
  const time = s < 60 ? `${s.toFixed(1)} s` : `${Math.floor(s / 60)} min ${Math.floor(s % 60)} s`;
  switch (state) {
    case "stopped": return `Stopped after ${time}`;
    case "slow": return `Stopped after ${time} because it took too long`;
    case "closed": return `Closed after ${time}`;
    default: return code ? `Failed with exit code ${code} after ${time}` : `Finished in ${time}`;
  }
}

/** A command as the reply shows it, with the comments above it. */
export interface Command {
  text: string;
  /** What Run types, one line each. There is more than one when a command
   *  only changes something for the next, such as the folder. Empty when the
   *  command has to be filled in first. */
  run: string[];
}

const anywhere = new Set(["bash", "sh", "shell", "zsh", "console", "terminal", "shellsession", "shell-session"]);
const onWindows = new Set(["powershell", "pwsh", "ps1", "ps", "posh", "cmd", "bat", "batch", "dos"]);

// Control and format characters can hide or reorder part of a line.
const hidden = /[\p{Cc}\p{Cf}\u2028\u2029]/u;
const comment = /^(?:#(?!!)|::|rem\b)/i;
// The sign a terminal shows before what is typed, copied along with it.
const prompt = /^(?:[$>]\s+|PS(?: [^>]*)?>\s*)/;
// Changes the folder, a variable or the Python environment, and nothing else.
const prepares = /^(?:cd|chdir|pushd|sl|set-location|push-location|export|set|source|conda|nvm|fnm|\.)\s|^cd\.\.|^\$\w[\w:]*\s*=|^\w+=\S*$|\bactivate(?:\.\w+)?$/i;
const blank = /<[A-Za-z][\w .-]*>/; // <name-here>, to fill in

/** The commands in a block, or null when it isn't one of commands alone.
 *  `writing` says the block isn't finished yet, so its end may be missing. */
export function commandsIn(code: string, fence: string, windows: boolean, writing = false): Command[] | null {
  if (!anywhere.has(fence) && !(windows && onWindows.has(fence))) return null;
  const lines = code.replace(/\r\n?/g, "\n").replace(/\t/g, "  ").split("\n").map((l) => l.trimEnd());
  if (lines.some((l) => hidden.test(l) || l.startsWith("#!"))) return null;

  const signs = lines.some((l) => prompt.test(l.trim()));
  const found: Command[] = [];
  let shown: string[] = []; // the lines of the command being read
  let line = "", more = false;
  for (const raw of lines) {
    let text = raw.trim();
    if (!text) { if (more) return null; continue; }
    if (!more && comment.test(text)) { shown.push(text); continue; }
    if (!more && signs) {
      if (!prompt.test(text)) return null; // what a command printed
      text = text.replace(prompt, "");
      shown.push(text);
    } else {
      shown.push(more ? raw : text);
    }
    const joined = continues(text, fence);
    line += joined ?? text;
    more = joined !== null;
    if (more) continue;
    const run = complete(line, windows);
    if (run === null) {
      if (!writing) return null;
      found.push({ text: shown.join("\n"), run: [] });
    } else {
      found.push({ text: shown.join("\n"), run: blank.test(run) ? [] : [run] });
    }
    shown = [];
    line = "";
  }
  if (more && !writing) return null;
  if (shown.length) {
    if (more) found.push({ text: shown.join("\n"), run: [] });
    else if (found.length) found[found.length - 1].text += "\n" + shown.join("\n");
  }
  if (!found.length) return null;

  // From a command that prepares for the next on, they run as one.
  const from = found.findIndex((c) => c.run.length > 0 && prepares.test(c.run[0]));
  if (from >= 0 && from < found.length - 1) {
    const rest = found.splice(from);
    const whole = rest.every((c, i) => c.run.length > 0 && (i === rest.length - 1 || !/(^|[^&])&$/.test(c.run[0])));
    found.push({ text: rest.map((c) => c.text).join("\n"), run: whole ? rest.flatMap((c) => c.run) : [] });
  }
  return found;
}

/** The line as it joins the next one, or null when the command ends here. */
function continues(line: string, fence: string): string | null {
  const sign = /^(?:cmd|bat|batch|dos)$/.test(fence) ? /\s*\^$/ : onWindows.has(fence) ? /\s*`$/ : /(?<!\\)\\$/;
  if (sign.test(line) || /\s\\$/.test(line)) return line.slice(0, -1).trimEnd() + " ";
  return /(?:\||&&)$/.test(line) || (onWindows.has(fence) && line.endsWith(",")) ? line + " " : null;
}

/** A command without the comment after it, or null when the shell would wait
 *  for the rest of it: an open quote or bracket, or part of a script. */
function complete(line: string, windows: boolean): string | null {
  const escape = windows ? "`" : "\\";
  let quote = "", depth = 0;
  for (let i = 0; i < line.length; i++) {
    const c = line[i];
    if (c === escape && quote !== "'") {
      if (++i === line.length) return null;
    } else if (quote) {
      if (c === quote) quote = "";
    } else if (c === '"' || c === "'") quote = c;
    else if (c === "<" && (line[i + 1] === "#" || (line[i + 1] === "<" && line[i + 2] !== "<" && line[i - 1] !== "<"))) return null;
    else if (c === "#" && (i === 0 || /\s/.test(line[i - 1]))) { line = line.slice(0, i); break; }
    else if ("([{".includes(c)) depth++;
    else if (")]}".includes(c) && --depth < 0) return null;
  }
  line = line.trim();
  if (quote || depth || !line) return null;
  if (!windows) {
    if (/^(?:then|else|elif|fi|do|done|esac)\b/.test(line)) return null;
    if (/^(?:if|for|while|until|case|select)\s/.test(line) && !/\b(?:fi|done|esac)$/.test(line)) return null;
  }
  return line;
}
