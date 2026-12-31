// Zooming the text of chats: Ctrl+scroll (Cmd+scroll or a pinch on a Mac),
// Ctrl+plus and Ctrl+minus, Ctrl+0 to go back to normal, and two fingers on a
// phone or a touch screen. Every chat on
// screen shares one size, and it is remembered for next time.
import { useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore, type RefObject } from "react";

const MIN = 0.6;
const MAX = 2;
const STEP = 1.1;
const DEFAULT = 1.1;
const above = (el: HTMLElement) => parseFloat(getComputedStyle(el).paddingTop) || 0;
const clamp = (z: number) => Math.min(MAX, Math.max(MIN, z || DEFAULT));

// The tests draw chats without a browser, so without storage.
let zoom = clamp(typeof localStorage === "undefined" ? 1.1 : Number(localStorage.getItem("chatZoom")));
const listeners = new Set<() => void>();
const subscribe = (l: () => void) => { listeners.add(l); return () => { listeners.delete(l); }; };

function setZoom(next: number) {
  next = clamp(next);
  if (Math.abs(next - 1) < 0.005) next = 1;
  if (next === zoom) return;
  zoom = next;
  localStorage.setItem("chatZoom", String(zoom));
  listeners.forEach((l) => l());
}

/**
 * The size to show a chat at. `box` is its scrolling element, which takes the
 * Ctrl+scroll and the pinch; `keys` says the keyboard shortcuts are for this chat.
 */
export function useChatZoom(box: RefObject<HTMLElement | null>, keys: boolean) {
  const size = useSyncExternalStore(subscribe, () => zoom, () => zoom);
  // The spot to hold still while the size changes, as a share of the whole
  // chat and a distance from the top of the box. Room the box leaves above the
  // chat, for the phone's buttons, doesn't change size.
  const hold = useRef<{ share: number; y: number } | null>(null);
  const [el, setEl] = useState<HTMLElement | null>(null);
  useEffect(() => setEl(box.current)); // the phone takes it away and brings it back

  useEffect(() => {
    if (!el) return;
    // At the end of the chat, stay at the end.
    const keep = (y: number) => {
      hold.current = el.scrollHeight - el.scrollTop - el.clientHeight > 32
        ? { share: (el.scrollTop + y - above(el)) / (el.scrollHeight - above(el)), y } : null;
    };
    const wheel = (e: WheelEvent) => {
      if (!e.ctrlKey && !e.metaKey) return;
      e.preventDefault();
      // A notch of a mouse wheel is about 100, about one step. A touchpad
      // pinch sends many small numbers, which each need to count for more.
      const by = Math.max(-100, Math.min(100, e.deltaY));
      keep(e.clientY - el.getBoundingClientRect().top);
      setZoom(zoom * Math.exp(-by / (Math.abs(by) < 40 ? 100 : 1000)));
    };
    // Not through React, whose wheel listener can't stop the page scrolling.
    el.addEventListener("wheel", wheel, { passive: false });

    // The size follows the distance between two fingers.
    const gap = (t: TouchList) => Math.hypot(t[0].clientX - t[1].clientX, t[0].clientY - t[1].clientY);
    let from: { gap: number; zoom: number } | null = null;
    const move = (e: TouchEvent) => {
      if (!from || e.touches.length !== 2) return;
      if (e.cancelable) e.preventDefault();
      keep((e.touches[0].clientY + e.touches[1].clientY) / 2 - el.getBoundingClientRect().top);
      const next = from.zoom * gap(e.touches) / from.gap;
      setZoom(Math.abs(next - 1) < 0.04 ? 1 : next); // normal is easy to find again
    };
    const touch = (e: TouchEvent) => {
      const two = e.touches.length === 2;
      if (two && e.type === "touchstart" && e.cancelable) e.preventDefault();
      // Listening only while two fingers are down keeps scrolling smooth.
      if (two && !from) el.addEventListener("touchmove", move, { passive: false });
      if (!two) el.removeEventListener("touchmove", move);
      from = two ? { gap: gap(e.touches) || 1, zoom } : null;
    };
    el.addEventListener("touchstart", touch, { passive: false });
    el.addEventListener("touchend", touch);
    el.addEventListener("touchcancel", touch);
    return () => {
      el.removeEventListener("wheel", wheel);
      el.removeEventListener("touchstart", touch);
      el.removeEventListener("touchend", touch);
      el.removeEventListener("touchcancel", touch);
      el.removeEventListener("touchmove", move);
    };
  }, [el]);

  useLayoutEffect(() => {
    const spot = hold.current;
    hold.current = null;
    const el = box.current;
    if (spot && el) el.scrollTop = spot.share * (el.scrollHeight - above(el)) + above(el) - spot.y;
  }, [size, box]);

  useEffect(() => {
    if (!keys) return;
    const mac = /Mac|iPhone|iPad/.test(navigator.platform);
    const key = (e: KeyboardEvent) => {
      if (e.altKey || !(mac ? e.metaKey : e.ctrlKey)) return;
      const next = e.key === "0" ? 1 : e.key === "=" || e.key === "+" ? zoom * STEP : e.key === "-" ? zoom / STEP : 0;
      if (!next) return;
      e.preventDefault();
      setZoom(next);
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, [keys]);

  return size;
}
