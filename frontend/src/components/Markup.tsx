import { useCallback, useEffect, useRef, useState, type KeyboardEvent as ReactKey, type MouseEvent, type PointerEvent, type ReactElement } from "react";
import { createPortal } from "react-dom";
import { IArrowUp, IBox, IClose, IEdit, IPointer, IText, IUndo } from "./Icons";
import { Tip } from "./Glow";

type Tool = "pen" | "arrow" | "box" | "text";
type Pt = [number, number];
interface Mark { tool: Tool; ink: string; pts: Pt[]; text?: string }

// The colours the user draws with. They become part of the picture that is
// sent, so they are picked to stand out on screenshots, not to match the app.
const INKS: [string, string][] = [["#facc15", "Yellow"], ["#f87171", "Red"], ["#ffffff", "White"], ["#111111", "Black"]];

const TOOLS: { id: Tool; label: string; tip: string; icon: ReactElement }[] = [
  { id: "pen", label: "Draw", tip: "Draw freely, to circle or underline things.", icon: <IEdit size={16} /> },
  { id: "arrow", label: "Arrow", tip: "Drag to point at something.", icon: <IPointer size={16} /> },
  { id: "box", label: "Box", tip: "Drag to put a box around something.", icon: <IBox size={16} /> },
  { id: "text", label: "Text", tip: "Click where the words should go, then type.", icon: <IText size={16} /> },
];

/** How thick lines are, so marks look the same on small and large pictures. */
const weight = (w: number, h: number) => Math.max(3, Math.round(Math.max(w, h) / 320));

function paint(ctx: CanvasRenderingContext2D, img: HTMLImageElement, marks: Mark[]) {
  const { width: w, height: h } = ctx.canvas;
  const lw = weight(w, h);
  ctx.clearRect(0, 0, w, h);
  ctx.drawImage(img, 0, 0, w, h);
  ctx.lineCap = "round";
  ctx.lineJoin = "round";
  for (const m of marks) {
    ctx.strokeStyle = ctx.fillStyle = m.ink;
    ctx.lineWidth = lw;
    const [a, b] = [m.pts[0], m.pts[m.pts.length - 1]];
    if (m.tool === "pen") {
      ctx.beginPath();
      m.pts.forEach(([x, y], i) => (i ? ctx.lineTo(x, y) : ctx.moveTo(x, y)));
      if (m.pts.length === 1) ctx.lineTo(a[0] + 0.1, a[1]); // a click leaves a dot
      ctx.stroke();
    } else if (m.tool === "arrow") {
      const ang = Math.atan2(b[1] - a[1], b[0] - a[0]), head = lw * 5;
      ctx.beginPath();
      ctx.moveTo(a[0], a[1]);
      ctx.lineTo(b[0], b[1]);
      for (const side of [-1, 1]) {
        ctx.moveTo(b[0], b[1]);
        ctx.lineTo(b[0] - head * Math.cos(ang + side * 0.5), b[1] - head * Math.sin(ang + side * 0.5));
      }
      ctx.stroke();
    } else if (m.tool === "box") {
      ctx.strokeRect(Math.min(a[0], b[0]), Math.min(a[1], b[1]), Math.abs(b[0] - a[0]), Math.abs(b[1] - a[1]));
    } else if (m.text) {
      // An outline in the opposite shade keeps words readable on any background.
      ctx.font = `650 ${lw * 6}px Inter, "Segoe UI", system-ui, sans-serif`;
      ctx.textBaseline = "top";
      ctx.lineWidth = lw * 0.9;
      ctx.strokeStyle = m.ink === "#111111" ? "#ffffff" : "#111111";
      m.text.split("\n").forEach((line, i) => {
        const y = a[1] + i * lw * 7.2;
        ctx.strokeText(line, a[0], y);
        ctx.fillText(line, a[0], y);
      });
    }
  }
}

/**
 * Draw on a picture the AI sent, add a note, and send it back to the chat.
 * The drawing happens on a copy; the original screenshot stays as it was.
 */
export function Markup({ src, caption, busy, onSend, onClose, onError }: {
  src: string; caption?: string; busy: boolean;
  onSend: (note: string, dataUrl: string) => Promise<void>;
  onClose: () => void; onError: (msg: string) => void;
}) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const [img, setImg] = useState<HTMLImageElement | null>(null);
  const [tool, setTool] = useState<Tool>("pen");
  const [ink, setInk] = useState(INKS[0][0]);
  const [marks, setMarks] = useState<Mark[]>([]);
  const [note, setNote] = useState("");
  const [sending, setSending] = useState(false);
  // Where a text mark is being typed: the spot in the picture, and on screen.
  const [typing, setTyping] = useState<{ at: Pt; left: number; top: number; size: number; text: string } | null>(null);
  const drawing = useRef<Mark | null>(null);
  const finished = useRef(false);

  useEffect(() => {
    const i = new Image();
    i.onload = () => setImg(i);
    i.onerror = () => { onError("This picture couldn't be opened for drawing."); onClose(); };
    i.src = src;
  }, [src]); // eslint-disable-line react-hooks/exhaustive-deps

  const redraw = useCallback((extra?: Mark | null) => {
    const ctx = canvas.current?.getContext("2d");
    if (ctx && img) paint(ctx, img, extra ? [...marks, extra] : marks);
  }, [img, marks]);
  useEffect(() => redraw(), [redraw]);

  // Several things end typing at once (a click elsewhere also takes the
  // focus away), so the ref makes sure the words are added only once.
  const typingRef = useRef(typing);
  typingRef.current = typing;
  const commitText = () => {
    const t = typingRef.current;
    typingRef.current = null;
    if (t?.text.trim()) setMarks((ms) => [...ms, { tool: "text", ink, pts: [t.at], text: t.text.trimEnd() }]);
    setTyping(null);
  };

  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if ((e.target as HTMLElement)?.tagName === "INPUT" || (e.target as HTMLElement)?.tagName === "TEXTAREA") return;
      if (e.key === "Escape") onClose();
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "z") { e.preventDefault(); setMarks((ms) => ms.slice(0, -1)); }
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, [onClose]);

  /** Turns a pointer position into a spot on the full-size picture. */
  const spot = (e: PointerEvent<HTMLCanvasElement>): Pt => {
    const c = e.currentTarget, r = c.getBoundingClientRect();
    return [(e.clientX - r.left) * (c.width / r.width), (e.clientY - r.top) * (c.height / r.height)];
  };

  const down = (e: PointerEvent<HTMLCanvasElement>) => {
    if (e.button !== 0 || !img) return;
    // A click away from the words being typed only finishes them.
    if (typing) { commitText(); finished.current = true; return; }
    // Text starts on the click instead, once the press has finished moving
    // the focus, or the new box would lose it straight away.
    if (tool === "text") return;
    const p = spot(e);
    e.currentTarget.setPointerCapture(e.pointerId);
    drawing.current = { tool, ink, pts: [p, p] };
    redraw(drawing.current);
  };
  const click = (e: MouseEvent<HTMLCanvasElement>) => {
    if (finished.current) { finished.current = false; return; }
    if (tool !== "text" || typingRef.current) return;
    const c = e.currentTarget, r = c.getBoundingClientRect(), scale = r.width / c.width;
    const at: Pt = [(e.clientX - r.left) / scale, (e.clientY - r.top) / scale];
    setTyping({ at, left: e.clientX - r.left, top: e.clientY - r.top, size: weight(c.width, c.height) * 6 * scale, text: "" });
  };
  const move = (e: PointerEvent<HTMLCanvasElement>) => {
    const d = drawing.current;
    if (!d) return;
    const p = spot(e);
    if (d.tool === "pen") d.pts.push(p);
    else d.pts[1] = p;
    redraw(d);
  };
  const up = () => {
    const d = drawing.current;
    drawing.current = null;
    if (!d) return;
    const [a, b] = [d.pts[0], d.pts[d.pts.length - 1]];
    // A click with the arrow or box tool would leave an invisible mark.
    if (d.tool !== "pen" && Math.hypot(b[0] - a[0], b[1] - a[1]) < 4) { redraw(); return; }
    setMarks((ms) => [...ms, d]);
  };

  const send = async () => {
    if (!canvas.current || !img || sending) return;
    setSending(true);
    try {
      redraw(); // make sure nothing half-drawn is left on it
      await onSend(note.trim(), canvas.current.toDataURL("image/png"));
    } catch {
      setSending(false);
    }
  };

  const noteKey = (e: ReactKey<HTMLTextAreaElement>) => {
    if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); send(); }
    if (e.key === "Escape") onClose();
  };

  return createPortal(<div className="markup fade-in" role="dialog" aria-label="Mark up picture">
    <div className="markup-bar">
      <div className="seg">
        {TOOLS.map((t) => <Tip key={t.id} tip={<><b>{t.label}</b>{t.tip}</>}>
          <button className={tool === t.id ? "on" : ""} onClick={() => { commitText(); setTool(t.id); }} aria-pressed={tool === t.id}>
            {t.icon} {t.label}
          </button>
        </Tip>)}
      </div>
      <div className="markup-inks" role="radiogroup" aria-label="Colour">
        {INKS.map(([c, name]) => <button key={c} role="radio" aria-checked={ink === c} aria-label={name} title={name}
          className={ink === c ? "on" : ""} style={{ background: c }} onClick={() => setInk(c)} />)}
      </div>
      <button className="btn small ghost" disabled={!marks.length} onClick={() => setMarks((ms) => ms.slice(0, -1))}><IUndo size={14} /> Undo</button>
      <button className="btn small ghost" disabled={!marks.length} onClick={() => setMarks([])}>Clear</button>
      <div className="spacer" />
      <button className="tool-btn round" onClick={onClose} aria-label="Close without sending" title="Close without sending"><IClose size={17} /></button>
    </div>

    <div className="markup-stage">
      <div className="markup-frame">
        {img ? <canvas ref={canvas} width={img.naturalWidth} height={img.naturalHeight}
          className={`tool-${tool}`} onPointerDown={down} onClick={click} onPointerMove={move} onPointerUp={up} onPointerCancel={up}
          aria-label={caption || "Picture to mark up"} />
          : <div className="muted">Opening the picture…</div>}
        {typing && <textarea className="markup-type" autoFocus rows={1} value={typing.text} placeholder="Type here"
          style={{ left: typing.left, top: typing.top, fontSize: Math.max(12, typing.size), color: ink }}
          onChange={(e) => setTyping({ ...typing, text: e.target.value })}
          onBlur={commitText}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); commitText(); }
            if (e.key === "Escape") { e.stopPropagation(); typingRef.current = null; setTyping(null); }
          }} />}
      </div>
    </div>

    <div className="markup-send">
      <textarea rows={1} value={note} onChange={(e) => setNote(e.target.value)} onKeyDown={noteKey}
        placeholder={busy ? "Say what to change. It sends when the current answer is done" : "Say what to change, or just send the picture"} />
      <Tip align="right" tip={<><b>Send</b>Sends the marked-up picture and your note to this chat.</>}>
        <button className="send-btn" onClick={send} disabled={!img || sending} aria-label="Send">
          {sending ? <span className="spin">◌</span> : <IArrowUp size={18} />}
        </button>
      </Tip>
    </div>
  </div>, document.body);
}
