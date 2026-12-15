import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { api, errText } from "../lib/api";
import { insertTranscript, maxSeconds, recordPrompt } from "../lib/dictation";
import { Tip } from "./Glow";
import { IClose, IMicrophone, IStop } from "./Icons";

type Phase = "idle" | "starting" | "recording" | "transcribing";

export function useDictation(
  input: RefObject<HTMLTextAreaElement | null>, scope: string,
  onDraft: (draft: string) => void, onError: (message: string) => void,
) {
  const [phase, setPhase] = useState<Phase>("idle");
  const [elapsed, setElapsed] = useState(0);
  const active = useRef<AbortController | null>(null);
  const finish = useRef<(() => void) | null>(null);

  function cancel() {
    active.current?.abort();
    active.current = null;
    finish.current = null;
    setPhase("idle");
  }

  // Cancel before a different chat can reuse this textarea.
  useLayoutEffect(() => {
    const escape = (e: KeyboardEvent) => { if (e.key === "Escape" && active.current) cancel(); };
    const hide = () => { if (document.hidden && active.current) cancel(); };
    window.addEventListener("keydown", escape);
    document.addEventListener("visibilitychange", hide);
    return () => {
      window.removeEventListener("keydown", escape);
      document.removeEventListener("visibilitychange", hide);
      cancel();
    };
  }, [scope]);

  useEffect(() => {
    if (phase !== "recording") return;
    const started = Date.now();
    const timer = window.setInterval(() => setElapsed(Math.floor((Date.now() - started) / 1000)), 1000);
    return () => window.clearInterval(timer);
  }, [phase]);

  async function start() {
    const el = input.current;
    if (!el || active.current) return;
    const controller = new AbortController();
    const { signal } = controller;
    active.current = controller;
    const original = el.value;
    const start = el.selectionStart, end = el.selectionEnd;
    setPhase("starting");
    setElapsed(0);
    try {
      const samples = await recordPrompt(signal, (stop) => {
        finish.current = () => {
          setPhase("transcribing");
          stop();
        };
        setPhase("recording");
      });
      if (signal.aborted) return;
      setPhase("transcribing");
      const id = String(Date.now());
      const interrupt = () => { void api.cancelDictation(id).catch(() => {}); };
      signal.addEventListener("abort", interrupt, { once: true });
      const text = await api.transcribePrompt(id, samples);
      signal.removeEventListener("abort", interrupt);
      if (signal.aborted || input.current !== el) return;
      // Preserve edits made by hand while recording or transcribing.
      const result = el.value === original
        ? insertTranscript(original, start, end, text)
        : insertTranscript(el.value, el.selectionStart, el.selectionEnd, text);
      onDraft(result.draft);
      requestAnimationFrame(() => {
        if (input.current !== el || el.value !== result.draft) return;
        el.focus();
        el.setSelectionRange(result.caret, result.caret);
      });
    } catch (error) {
      if (!signal.aborted) onError(errText(error));
    } finally {
      if (active.current === controller) {
        active.current = null;
        finish.current = null;
        setPhase("idle");
      }
    }
  }

  const button = phase === "idle" ? (
    <Tip align="right" tip={<><b>Dictate a prompt</b>Speak for up to two minutes. Audio stays on this computer. Review the text before sending.</>}>
      <button type="button" className="tool-btn round" aria-label="Dictate a prompt"
        onMouseDown={(e) => e.preventDefault()} onClick={start}>
        <IMicrophone size={18} />
      </button>
    </Tip>
  ) : (
    <div className="dictation">
      {phase === "recording" ? (
        <button type="button" className="tool-btn on" onClick={() => finish.current?.()} aria-label="Finish dictation"
          title="Stop recording and insert the text">
          <IStop size={12} /> Listening {Math.min(elapsed, maxSeconds)}s
        </button>
      ) : <span role="status">{phase === "starting" ? "Opening microphone…" : "Transcribing…"}</span>}
      <button type="button" className="tool-btn round" aria-label="Cancel dictation" title="Cancel dictation (Esc)" onClick={cancel}>
        <IClose size={16} />
      </button>
    </div>
  );
  return { button, busy: phase !== "idle" };
}
