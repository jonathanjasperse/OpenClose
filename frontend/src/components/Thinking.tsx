import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { IChevron } from "./Icons";
import { seconds } from "../lib/format";
import { appendWords } from "../lib/reveal";
import { useFollow } from "../lib/follow";

/**
 * Three small purple dots on a real 3D orbit. Each frame the dots' positions
 * are computed on a tilted ring whose tilt also swings around the vertical
 * axis, then projected with perspective: near dots are bigger, brighter and
 * drawn in front; far dots are smaller and dimmer.
 */
export function OrbitDots() {
  const box = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    const dots = Array.from(box.current?.children ?? []) as HTMLElement[];
    const still = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    const R = 5, F = 3.2, TILT = 1.12; // radius px, perspective, ring tilt (rad)
    let raf = 0;
    const draw = (now: number) => {
      const t = still ? 0.6 : now / 1000;
      const yaw = t * 1.1;                          // ring swings around vertical axis
      const sinA = Math.sin(TILT), cosA = Math.cos(TILT);
      const sinY = Math.sin(yaw), cosY = Math.cos(yaw);
      dots.forEach((d, i) => {
        const th = t * 4.2 + (i * 2 * Math.PI) / 3; // position on the ring
        const cx = Math.cos(th), sz = Math.sin(th);
        const y = -sz * sinA, z1 = sz * cosA;         // tilt the ring towards the viewer
        const x = cx * cosY + z1 * sinY;              // then swing it around
        const z = -cx * sinY + z1 * cosY;
        const s = F / (F - z);                        // perspective
        d.style.transform = `translate(${(x * R * s).toFixed(2)}px, ${(-y * R * 0.9 * s).toFixed(2)}px) scale(${(0.55 + 0.45 * s * s).toFixed(3)})`;
        d.style.opacity = (0.4 + 0.6 * (z + 1) / 2).toFixed(2);
        d.style.zIndex = String(Math.round((z + 1) * 10));
      });
      if (!still) raf = requestAnimationFrame(draw);
    };
    raf = requestAnimationFrame(draw);
    return () => cancelAnimationFrame(raf);
  }, []);
  return (
    <span className="orbit" aria-hidden ref={box}>
      <span className="od" /><span className="od" /><span className="od" />
    </span>
  );
}

/** Text with a slow white shine sweeping left to right. */
export function Shine({ children }: { children: React.ReactNode }) {
  return <span className="shine">{children}</span>;
}

/**
 * Minutes since the message was sent, to one decimal place, so a long reply
 * shows it is still going. It counts the whole reply, not just one step.
 */
export function Elapsed({ since }: { since?: number }) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!since) return;
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, [since]);
  if (!since) return null;
  return <span className="elapsed">{(Math.max(0, now - since) / 60000).toFixed(1)} min</span>;
}

export function ThinkingLine({ text = "Thinking", since }: { text?: string; since?: number }) {
  return (
    <div className="status-line fade-in">
      <OrbitDots />
      <Shine>{text}</Shine>
      <Elapsed since={since} />
    </div>
  );
}

/**
 * The thought card: slightly open by default so you can watch the model
 * reason, with older lines fading out at the top as new ones push them up.
 * Click to expand and read everything.
 */
export function ThoughtCard({
  text, active, secondsTaken, defaultOpen = false, coding = false, status, since,
}: { text: string; active: boolean; secondsTaken?: number; defaultOpen?: boolean; coding?: boolean; status?: string; since?: number }) {
  const [open, setOpen] = useState(defaultOpen);
  const { ref: body, keepUp, handlers } = useFollow<HTMLDivElement>();
  const [elapsed, setElapsed] = useState(0);
  // The first paint is whatever was already there (e.g. an old message being
  // opened); only thoughts that arrive afterwards pop in word by word.
  const painted = useRef(false);

  useEffect(() => {
    if (!active || coding) return;
    const start = Date.now();
    const t = setInterval(() => setElapsed((Date.now() - start) / 1000), 1000);
    return () => clearInterval(t);
  }, [active, coding]);

  // Add the newly generated words without disturbing the ones already shown.
  useLayoutEffect(() => {
    const el = body.current;
    if (el) appendWords(el, text.trim() || "…", painted.current);
    // Opening a coding disclosure mounts a fresh body, even for a saved reply.
    painted.current = !!el;
  }, [text, open]);

  // Keep the newest thoughts in view while collapsed, and while open and still
  // thinking unless you scrolled up inside the card to read.
  useLayoutEffect(() => {
    if (!open) keepUp(true);
    else if (active) keepUp();
  }, [text, open, active]);

  if (coding) {
    return (
      <>
        <button type="button" className="status-line working-toggle" aria-expanded={open}
          onClick={() => setOpen((v) => !v)}>
          {active ? <><OrbitDots /><Shine>{status || "Working"}</Shine><Elapsed since={since} /></>
            : <span>{secondsTaken ? `Worked for ${seconds(secondsTaken)}` : "Worked"}</span>}
          <IChevron size={15} />
        </button>
        {open && <div className="thought open">
          <div className="thought-body" ref={body} {...handlers} />
        </div>}
      </>
    );
  }

  const label = active
    ? null
    : `Thought for ${seconds(secondsTaken ?? elapsed)}`;

  return (
    <div className={`thought ${open ? "open" : ""}`}>
      <button className="thought-head" onClick={() => setOpen(!open)} aria-expanded={open}>
        {active ? (<><OrbitDots /><Shine>Thinking</Shine><Elapsed since={since} /></>) : <span>{label}</span>}
        <span className="chev"><IChevron size={16} /></span>
      </button>
      <div className="thought-body" ref={body} {...handlers} />
    </div>
  );
}
