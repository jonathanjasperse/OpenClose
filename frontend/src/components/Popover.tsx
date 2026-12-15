import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent as KeyEvent, type ReactNode } from "react";
import { createPortal } from "react-dom";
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
  const [pos, setPos] = useState<{ top: number; left: number } | null>(null);

  useLayoutEffect(() => {
    if ((!anchor && !at) || !ref.current) return;
    const a = at ? { left: at.x, right: at.x, top: at.y, bottom: at.y - 6 } : anchor!.getBoundingClientRect();
    const m = ref.current.getBoundingClientRect();
    let left = align === "right" ? a.right - m.width : a.left;
    let top = above ? a.top - m.height - 6 : a.bottom + 6;
    if (top + m.height > window.innerHeight - 8) top = a.top - m.height - 6;
    if (top < 8) top = 8;
    left = Math.max(8, Math.min(left, window.innerWidth - m.width - 8));
    setPos({ top, left });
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
      style={{ top: pos?.top ?? -9999, left: pos?.left ?? -9999, width, visibility: pos ? "visible" : "hidden" }}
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

/** Full-screen image viewer. */
export function Lightbox({ src, onClose }: { src: string; onClose: () => void }) {
  useEffect(() => {
    const key = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, [onClose]);
  return createPortal(<div className="lightbox" onClick={onClose}><img src={src} alt="" /></div>, document.body);
}
