// One terminal in the side panel, running the user's own shell.
import { useEffect, useImperativeHandle, useRef, useState, type Ref } from "react";
import { Terminal } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import { SerializeAddon } from "@xterm/addon-serialize";
import { WebLinksAddon } from "@xterm/addon-web-links";
import "@xterm/xterm/css/xterm.css";
import { api, clipboard, errText } from "../lib/api";
import { isLocal, lastAddress } from "../lib/addresses";
import { isLight, onTheme } from "../lib/theme";
import type { TerminalState } from "../lib/types";
import { IGlobe } from "./Icons";

const DARK = { background: "#000000", foreground: "#e6e3dd", cursor: "#faf9f6", selectionBackground: "rgba(255,255,255,0.25)", black: "#2c2b2b", brightBlack: "#7c7770" };
// The usual terminal colours are made for black. These can be read on white.
const LIGHT = {
  background: "#ffffff", foreground: "#1f1d1b", cursor: "#1b1a18", cursorAccent: "#ffffff", selectionBackground: "rgba(0,0,0,0.16)",
  black: "#1f1d1b", red: "#b42318", green: "#1a7f37", yellow: "#8a5a00", blue: "#0a5ec2", magenta: "#9a2c94", cyan: "#0b7285", white: "#5f5b55",
  brightBlack: "#6f6a63", brightRed: "#c9362a", brightGreen: "#1f7a34", brightYellow: "#8f6400", brightBlue: "#1f6fd1", brightMagenta: "#a83aa2", brightCyan: "#0f7d91", brightWhite: "#3b3835",
};

const mac = /Mac/.test(navigator.platform);
// Windows repaints the screen itself after a change of size, so xterm must not
// pull old lines back onto it. Giving it the version of Windows as well would
// stop it wrapping long lines, and cut their ends off in a narrow terminal.
const windows = /Win/.test(navigator.platform);
// What the terminal answers by itself when a program asks, not typing.
const answer = /^\x1b(?:\[[?>]?[\d;]*\$?[Rcny]|\[[IO]$|\[<|[\]P])/;

/** Commands the user clicked Run on, and the chat they are in. */
export interface FromChat { commands: string[]; chat: string }

export interface TerminalHandle {
  /** Runs commands from a reply here. False, doing nothing, unless the shell
   *  is waiting for a command and nothing is half typed. */
  run: (from: FromChat) => Promise<boolean>;
  /** Lets go of the terminal so another window can show it. The shell keeps
   *  running, and what it prints meanwhile waits. Null while it is starting. */
  leave: () => Promise<Omit<TerminalState, "name" | "project"> | null>;
  /** Takes it back after all. */
  stay: () => void;
}

export function TerminalPane({ ref, active, project, saved, first, onRan, onAddress, onShow, onError }: {
  ref?: Ref<TerminalHandle>; active: boolean; project: string;
  /** A terminal that was in another window. */
  saved?: TerminalState;
  /** Commands from a reply to run once the shell is ready. */
  first?: FromChat;
  /** Commands from this chat were run here. */
  onRan: (chat: string) => void;
  /** The terminal printed the address of a page on this computer. */
  onAddress: (url: string) => void;
  onShow: (url: string) => void;
  onError: (m: string) => void;
}) {
  const box = useRef<HTMLDivElement>(null);
  const term = useRef<Terminal | null>(null);
  const fit = useRef<() => void>(() => {});
  const run = useRef<TerminalHandle["run"]>(async () => false);
  const leave = useRef<TerminalHandle["leave"]>(async () => null);
  const stay = useRef(() => {});
  useImperativeHandle(ref, () => ({ run: (c) => run.current(c), leave: () => leave.current(), stay: () => stay.current() }), []);
  const [address, setAddress] = useState(() => (saved && lastAddress(saved.text)) || "");

  useEffect(() => {
    const id = saved?.id ?? crypto.randomUUID();
    const t = new Terminal({
      ...(saved && { cols: saved.cols, rows: saved.rows }),
      fontFamily: getComputedStyle(document.documentElement).getPropertyValue("--mono"), fontSize: 13, lineHeight: 1.2,
      cursorBlink: true, scrollback: 8000, allowProposedApi: false,
      ...(windows && { windowsPty: { backend: "conpty" as const } }),
      theme: isLight() ? LIGHT : DARK,
    });
    const fitter = new FitAddon();
    t.loadAddon(fitter);
    const picture = new SerializeAddon();
    t.loadAddon(picture);
    t.loadAddon(new WebLinksAddon((_e, url) => (isLocal(url) ? onShow(url) : void api.openURL(url))));
    t.open(box.current!);
    term.current = t;
    let on = true;
    const dressed = onTheme(() => { t.options.theme = isLight() ? LIGHT : DARK; });

    // What is typed is sent in order: one call at a time, with whatever was
    // typed meanwhile in the next.
    let typed = "", sending = false, half = false;
    const send = async () => {
      if (sending) return;
      sending = true;
      while (typed && on) {
        const text = typed;
        typed = "";
        await api.writeTerminal(id, text).catch(() => {});
      }
      sending = false;
    };
    t.onData((d) => {
      if (!answer.test(d)) half = !/[\r\x03]$/.test(d);
      typed += d;
      send();
    });

    // The shell shows its prompt and has been quiet for a moment.
    let heard = 0;
    const waiting = () => {
      const b = t.buffer.active;
      return b.type === "normal" && heard > 0 && Date.now() - heard > 250
        && !!b.getLine(b.baseY + b.cursorY)?.translateToString(true, 0, b.cursorX).trim();
    };
    let opened = false, over = false;
    let soon = first?.commands.join("\n"); // runs once the shell is ready
    run.current = async (from) => {
      // Clicked again because nothing happened yet.
      if (soon !== undefined && soon === from.commands.join("\n")) return true;
      return type(from);
    };
    const enter = async ({ commands, chat }: FromChat) => {
      const ran = await api.runInTerminal(id, chat, commands);
      if (ran) onRan(chat);
      return ran;
    };
    const type = async (from: FromChat) => {
      if (!opened || over || half || typed || !waiting()) return false;
      heard = Date.now(); // so a second click doesn't type behind this one
      const ran = await enter(from);
      if (ran) { t.scrollToBottom(); t.focus(); }
      return ran;
    };

    const copy = () => { const s = t.getSelection(); if (s) { clipboard.write(s); t.clearSelection(); } return !!s; };
    const paste = () => clipboard.read().then((s) => { if (s) t.paste(s); }).catch(() => {});
    // Ctrl+C copies when something is selected and stops the program when not,
    // and Ctrl+V pastes, as in other terminals on Windows.
    t.attachCustomKeyEventHandler((e) => {
      if (mac || e.type !== "keydown" || !e.ctrlKey || e.altKey) return true;
      const key = e.key.toLowerCase();
      if (key === "c" && (e.shiftKey || t.hasSelection()) && (copy() || e.shiftKey)) { e.preventDefault(); return false; }
      if (key === "v") { e.preventDefault(); paste(); return false; }
      return true;
    });
    const menu = (e: MouseEvent) => { e.preventDefault(); e.stopPropagation(); if (!copy()) paste(); };
    box.current!.addEventListener("contextmenu", menu);

    // One from another window first shows what was on it, at the size it had.
    let size = saved ? `${saved.cols}x${saved.rows}` : "", drawn = !saved;
    if (saved) t.write(saved.text, () => { drawn = true; if (on) fit.current(); });
    fit.current = () => {
      if (!drawn || !box.current?.offsetWidth) return; // hidden: keep the size it had
      fitter.fit();
      const now = `${t.cols}x${t.rows}`;
      if (opened && now !== size) { size = now; api.resizeTerminal(id, t.cols, t.rows).catch(() => {}); }
    };
    let timer = 0;
    const watch = new ResizeObserver(() => { clearTimeout(timer); timer = window.setTimeout(() => fit.current(), 60); });
    watch.observe(box.current!);
    fit.current();

    // A new shell takes a moment to show its prompt. If it never seems to,
    // as with an unusual one, the commands are typed anyway: it reads them
    // when it gets there.
    const start = async (from: FromChat) => {
      try {
        for (const began = Date.now(); on && !over && Date.now() - began < 12000;) {
          if (await type(from)) return;
          await new Promise((next) => setTimeout(next, 100));
        }
        if (on && !over && !(!half && await enter(from))) onError("The terminal was still busy starting, so the command didn't run. Click Run again in a moment.");
      } catch (e) { onError(errText(e)); } finally { soon = undefined; }
    };

    const reader = crypto.randomUUID();
    let leaving = false, following = Promise.resolve();
    const follow = async () => {
      await api.attachTerminal(id, reader).catch(() => {});
      let tail = "";
      while (on && !leaving) {
        const out = await api.readTerminal(id, reader).catch(() => null);
        if (!out || out.moved || !on) break;
        await new Promise<void>((done) => t.write(out.text, done));
        heard = Date.now();
        const found = lastAddress(tail += out.text);
        tail = tail.slice(-400);
        if (found) { setAddress(found); onAddress(found); }
        if (out.ended) {
          over = true;
          t.options.cursorBlink = false;
          t.write("\r\n\x1b[90mThis terminal has ended. Close its tab, or open another with +.\x1b[0m");
          break;
        }
      }
    };
    leave.current = async () => {
      if (!opened || soon !== undefined || leaving) return null;
      leaving = true;
      await api.attachTerminal(id, "").catch(() => {});
      await following;
      return { id, text: picture.serialize({ scrollback: 4000 }), cols: t.cols, rows: t.rows, over };
    };
    stay.current = () => { leaving = false; if (!over) following = follow(); };

    (async () => {
      try {
        if (!saved) await api.openTerminal(id, project, t.cols, t.rows);
      } catch (e) {
        soon = undefined;
        if (on) { t.write(errText(e)); onError(errText(e)); }
        return;
      }
      opened = true;
      if (!on) { api.closeTerminal(id); return; }
      fit.current();
      if (first) start(first);
      following = follow();
    })();
    return () => {
      on = false;
      watch.disconnect();
      clearTimeout(timer);
      if (opened && !leaving) api.closeTerminal(id);
      dressed();
      t.dispose();
      term.current = null;
    };
    // A terminal keeps the folder it was opened in.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    if (!active) return;
    fit.current();
    term.current?.focus();
  }, [active]);

  return (
    <div className="pane" hidden={!active}>
      <div className="pane-term" ref={box} />
      {address && <button className="term-page" onClick={() => onShow(address)}><IGlobe size={14} /> Show {address.replace(/^https?:\/\//, "").replace(/\/$/, "")} in the browser here</button>}
    </div>
  );
}
