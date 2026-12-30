import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent as KeyEvent, type PointerEvent, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { chatPictures, useTurn, type ChatPicture } from "../lib/pictures";
import { ICheck, IChevron } from "./Icons";

/** A small floating menu anchored to an element, or opened at a point such
 *  as the mouse for a right-click menu. Closes on outside click / Esc. */
export function Menu({
  anchor, at, onClose, children, align = "left", above = false, width,
}: {
  anchor: HTMLElement | null; onClose: () => void; children: ReactNode;
  /** Where to open instead of below the anchor, in window coordinates. */
  at?: { x: number; y: number };
  align?: "left" | "right"; above?: boolean; width?: number;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<{ top: number; left: number; maxHeight: number } | null>(null);

  useLayoutEffect(() => {
    if ((!anchor && !at) || !ref.current) return;
    const a = at ? { left: at.x, right: at.x, top: at.y, bottom: at.y - 6 } : anchor!.getBoundingClientRect();
    const m = ref.current.getBoundingClientRect();
    // Open on the side asked for if it fits there, or else where there is more
    // room. A list too long for that side scrolls, so none of it is ever out
    // of reach and it never covers the button it came from.
    const height = ref.current.scrollHeight + 2; // with its border, before any limit
    const over = a.top - 14, under = window.innerHeight - a.bottom - 14;
    const up = above ? height <= over || over >= under : height > under && over > under;
    const maxHeight = Math.max(120, up ? over : under), shown = Math.min(height, maxHeight);
    const top = Math.max(8, Math.min(up ? a.top - shown - 6 : a.bottom + 6, window.innerHeight - shown - 8));
    const left = Math.max(8, Math.min(align === "right" ? a.right - m.width : a.left, window.innerWidth - m.width - 8));
    setPos({ top, left, maxHeight });
  }, [anchor, at, align, above]);

  useEffect(() => {
    const down = (e: MouseEvent) => {
      if (ref.current?.contains(e.target as Node) || anchor?.contains(e.target as Node)) return;
      onClose();
    };
    const key = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("mousedown", down);
    window.addEventListener("keydown", key);
    window.addEventListener("resize", onClose);
    return () => {
      window.removeEventListener("mousedown", down);
      window.removeEventListener("keydown", key);
      window.removeEventListener("resize", onClose);
    };
  }, [anchor, onClose]);

  return createPortal(
    <div
      ref={ref}
      className="menu"
      style={{ top: pos?.top ?? -9999, left: pos?.left ?? -9999, maxHeight: pos?.maxHeight, width, visibility: pos ? "visible" : "hidden" }}
      onClick={(e) => e.stopPropagation()}
    >
      {children}
    </div>,
    document.body,
  );
}

export interface Choice { value: string; name: string; note: string; icon: ReactNode; }

/**
 * A button that opens a menu of choices, each with a one-line explanation.
 * Use it instead of a native <select>: in the app window a native dropdown
 * opens as a separate system popup that can flash as a black box.
 */
export function Picker({
  label, title = label, choices, value, onPick, icon, className = "", disabled, foot, width = 248,
}: {
  label: string; title?: string; choices: Choice[]; value: string; onPick: (value: string) => void;
  icon?: ReactNode; className?: string; disabled?: boolean; foot?: ReactNode; width?: number;
}) {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const list = useRef<HTMLDivElement>(null);
  const current = choices.find((c) => c.value === value) ?? choices[0];
  // The menu stays hidden until it is positioned, so focus the current choice
  // a frame later (lets the keyboard pick straight away).
  useEffect(() => {
    if (!anchor) return;
    const id = requestAnimationFrame(() => list.current?.querySelector<HTMLElement>('[aria-checked="true"]')?.focus());
    return () => cancelAnimationFrame(id);
  }, [anchor]);
  // Hand focus back to the button first: a choice may open a dialog that takes it.
  const pick = (v: string) => { anchor?.focus(); setAnchor(null); if (v !== value) onPick(v); };
  // Up and down arrows move between choices, like the dropdown this replaces.
  const keys = (e: KeyEvent<HTMLDivElement>) => {
    if (e.key === "Escape") anchor?.focus();
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    e.preventDefault();
    const items = [...e.currentTarget.querySelectorAll("button")];
    const at = items.indexOf(document.activeElement as HTMLButtonElement);
    items[(at + (e.key === "ArrowDown" ? 1 : items.length - 1)) % items.length]?.focus();
  };
  return <>
    <button className={`model-btn picker-btn ${className}`} aria-label={`${label}: ${current.name}`} disabled={disabled}
      aria-haspopup="menu" aria-expanded={!!anchor} onClick={(e) => setAnchor(anchor ? null : e.currentTarget)}>
      {icon ?? current.icon}<span>{current.name}</span><IChevron size={14} />
    </button>
    {anchor && <Menu anchor={anchor} onClose={() => setAnchor(null)} align="right" above width={width}>
      <div className="menu-title label">{title}</div>
      <div ref={list} role="menu" aria-label={label} onKeyDown={keys}>
        {choices.map((c) => <button key={c.value} role="menuitemradio" aria-checked={c.value === current.value}
          className="pick" onClick={() => pick(c.value)}>
          <span className="pick-icon">{c.icon}</span>
          <span className="pick-text"><span>{c.name}</span><small>{c.note}</small></span>
          {c.value === current.value && <ICheck size={15} />}
        </button>)}
      </div>
      {foot && <><div className="sep" /><div className="menu-foot">{foot}</div></>}
    </Menu>}
  </>;
}

/** Simple yes/no dialog (native confirm() isn't available on every platform). */
export function Confirm({
  title, body, confirmLabel = "Delete", danger = true, onConfirm, onCancel,
}: {
  title: string; body?: ReactNode; confirmLabel?: string; danger?: boolean;
  onConfirm: () => void; onCancel: () => void;
}) {
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape") onCancel();
      if (e.key === "Enter") onConfirm();
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, [onCancel, onConfirm]);
  return createPortal(
    <div className="modal-backdrop" onMouseDown={onCancel}>
      <div className="modal" onMouseDown={(e) => e.stopPropagation()}>
        <h3>{title}</h3>
        {body && <div className="modal-body">{body}</div>}
        <div className="modal-actions">
          <button className="btn ghost" onClick={onCancel}>Cancel</button>
          <button className={`btn ${danger ? "danger-solid" : "primary"}`} onClick={onConfirm} autoFocus>{confirmLabel}</button>
        </div>
      </div>
    </div>,
    document.body,
  );
}

export interface Toast { id: number; text: string; kind?: "error" | "info"; }

export function Toasts({ items, onDismiss }: { items: Toast[]; onDismiss: (id: number) => void }) {
  return (
    <div className="toasts">
      {items.map((t) => (
        <div key={t.id} className={`toast ${t.kind === "error" ? "error" : ""}`} onClick={() => onDismiss(t.id)}>
          {t.text}
        </div>
      ))}
    </div>
  );
}

const none: ChatPicture[] = [];
const fileURL = (id: string) => `/files/${id}`;

/** Full-screen image viewer. From a picture in a chat, the buttons at the
 *  sides, the arrow keys and a swipe lead to the chat's other pictures. */
export function Lightbox({ src, messages, onOpen, onClose }: {
  src: string; messages?: Parameters<typeof chatPictures>[0]; onOpen: (src: string) => void; onClose: () => void;
}) {
  const list = messages ? chatPictures(messages) : none;
  const { at, turn } = useTurn(list, src.slice(fileURL("").length), fileURL, (p) => onOpen(fileURL(p.id)));
  const [slide, setSlide] = useState(0);
  const from = useRef<{ x: number; y: number }>(undefined);
  const moved = useRef(false); // the click after a swipe doesn't close it
  const wheel = useRef({ far: 0, time: 0, done: false });
  const several = at >= 0 && list.length > 1;
  useEffect(() => {
    const key = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, [onClose]);
  const lift = (e: PointerEvent) => {
    if (!from.current) return;
    from.current = undefined;
    setSlide(0);
    if (e.type === "pointerup" && Math.abs(slide) > 70) turn(slide < 0 ? 1 : -1)?.();
  };
  const side = (by: 1 | -1) => {
    const go = turn(by);
    // At either end the button stays and does nothing, so that one click too
    // many doesn't close the picture.
    return <button className={`turn ${by < 0 ? "last" : "next"}`} aria-label={by < 0 ? "Previous picture" : "Next picture"} aria-disabled={!go}
      onClick={(e) => { e.stopPropagation(); go?.(); }}><IChevron size={24} /></button>;
  };
  return createPortal(<div className={`lightbox ${several ? "several" : ""}`} role="dialog" aria-modal="true" aria-label="Picture"
    onClick={() => { if (!moved.current) onClose(); }}
    onPointerDown={(e) => {
      moved.current = false;
      if (!several || !e.isPrimary || e.button !== 0 || (e.target as Element).closest("button")) return;
      from.current = { x: e.clientX, y: e.clientY };
      e.currentTarget.setPointerCapture(e.pointerId);
    }}
    onPointerMove={(e) => {
      if (!from.current || !e.isPrimary) return;
      const by = e.clientX - from.current.x;
      if (Math.hypot(by, e.clientY - from.current.y) > 9) moved.current = true;
      if (moved.current) setSlide(turn(by < 0 ? 1 : -1) ? by : by / 4);
    }}
    onPointerUp={lift} onPointerCancel={lift}
    onWheel={(e) => {
      // Two fingers sideways on a touchpad. One swipe goes one picture on,
      // however long the page would have kept rolling.
      const w = wheel.current;
      if (e.timeStamp - w.time > 180) { w.far = 0; w.done = false; }
      w.time = e.timeStamp;
      if (Math.abs(e.deltaX) <= Math.abs(e.deltaY)) return;
      w.far += e.deltaX;
      if (w.done || Math.abs(w.far) < 60) return;
      w.done = true;
      turn(w.far > 0 ? 1 : -1)?.();
    }}>
    <img src={src} alt={list[at]?.caption || list[at]?.name || ""} draggable={false} style={slide ? { transform: `translateX(${slide}px)` } : undefined} />
    {several && <>{side(-1)}{side(1)}<span className="count" aria-live="polite">{at + 1} of {list.length}</span></>}
  </div>, document.body);
}
