import { useEffect, useId, useRef, useState } from "react";

// A plain eye with a slit for a pupil, a little alien, inside a soft,
// eight-lobed outline. Drawn on a square of 24.
const OUTLINE = "M12 1.35C12.7 1.35 13.37 1.78 13.93 2.29C14.49 2.8 14.95 3.32 15.5 3.55C16.05 3.78 16.74 3.73 17.5 3.77C18.26 3.8 19.04 3.98 19.53 4.47C20.02 4.96 20.2 5.74 20.23 6.5C20.27 7.26 20.22 7.95 20.45 8.5C20.68 9.05 21.2 9.51 21.71 10.07C22.22 10.63 22.65 11.3 22.65 12C22.65 12.7 22.22 13.37 21.71 13.93C21.2 14.49 20.68 14.95 20.45 15.5C20.22 16.05 20.27 16.74 20.23 17.5C20.2 18.26 20.02 19.04 19.53 19.53C19.04 20.02 18.26 20.2 17.5 20.23C16.74 20.27 16.05 20.22 15.5 20.45C14.95 20.68 14.49 21.2 13.93 21.71C13.37 22.22 12.7 22.65 12 22.65C11.3 22.65 10.63 22.22 10.07 21.71C9.51 21.2 9.05 20.68 8.5 20.45C7.95 20.22 7.26 20.27 6.5 20.23C5.74 20.2 4.96 20.02 4.47 19.53C3.98 19.04 3.8 18.26 3.77 17.5C3.73 16.74 3.78 16.05 3.55 15.5C3.32 14.95 2.8 14.49 2.29 13.93C1.78 13.37 1.35 12.7 1.35 12C1.35 11.3 1.78 10.63 2.29 10.07C2.8 9.51 3.32 9.05 3.55 8.5C3.78 7.95 3.73 7.26 3.77 6.5C3.8 5.74 3.98 4.96 4.47 4.47C4.96 3.98 5.74 3.8 6.5 3.77C7.26 3.73 7.95 3.78 8.5 3.55C9.05 3.32 9.51 2.8 10.07 2.29C10.63 1.78 11.3 1.35 12 1.35Z";
const LIDS = "M5.5 12C8.3 7.5 15.7 7.5 18.5 12C15.7 16.5 8.3 16.5 5.5 12Z";
const PUPIL = "M12 9.9C12.95 11.2 12.95 12.8 12 14.1C11.05 12.8 11.05 11.2 12 9.9Z";
const drawn = { viewBox: "0 0 24 24", fill: "none", stroke: "currentColor", strokeLinecap: "round", strokeLinejoin: "round", "aria-hidden": true } as const;

/** Agent mode's mark, as a small sign. */
export function AgentMark({ size = 21 }: { size?: number }) {
  return (
    <svg width={size} height={size} {...drawn}>
      <path strokeWidth={1.9} d={OUTLINE} />
      <g strokeWidth={1.6}>
        <path d={LIDS} />
        <path d={PUPIL} fill="currentColor" strokeWidth={0.5} />
      </g>
    </svg>
  );
}

const between = (from: number, to: number) => from + Math.random() * (to - from);

/** Beams from the rim of the eye out past the edge of the window, spread
 *  evenly enough to go in every direction. */
export function beams(count = 18) {
  return Array.from({ length: count }, (_, i) => {
    const angle = (i + between(-0.3, 0.3)) / count * 2 * Math.PI, x = Math.cos(angle), y = Math.sin(angle);
    const rim = 1 / Math.hypot(x / 7.3, y / 4.4);
    return { x1: 12 + x * rim, y1: 12 + y * rim, x2: 12 + x * 260, y2: 12 + y * 260, wait: Math.round(between(120, 320)), wide: i % 2 === 0 };
  });
}
/** How long the beams last, as in shared.css. */
const ZAP = 1500;

/** The mark on agent mode's start screens, where it is alive. It hovers,
 *  blinks and looks around, at moments that never repeat. Touch it and its eye
 *  rolls back into its head and it fires in all directions. */
export function AgentEye({ size }: { size: number }) {
  const lids = useRef<SVGGElement>(null), pupil = useRef<SVGGElement>(null);
  const inside = useId();
  const [fired, setFired] = useState<ReturnType<typeof beams>>();
  useEffect(() => {
    if (fired) {
      const over = setTimeout(() => setFired(undefined), ZAP);
      return () => clearTimeout(over);
    }
    if (matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    let blinks: ReturnType<typeof setTimeout>, looks: ReturnType<typeof setTimeout>;
    const blink = () => {
      lids.current?.animate([{ transform: "none" }, { transform: "scaleY(0.06)", offset: 0.45 }, { transform: "none" }],
        { duration: 190, easing: "ease-in-out", iterations: Math.random() < 0.25 ? 2 : 1 });
      blinks = setTimeout(blink, between(1300, 4000));
    };
    // A glance somewhere, sometimes a second one, and back to whoever is there.
    const look = (away: boolean) => {
      const angle = between(0, 2 * Math.PI);
      if (pupil.current) pupil.current.style.transform = away ? `translate(${3.3 * Math.cos(angle)}px, ${1.5 * Math.sin(angle)}px)` : "";
      looks = setTimeout(() => look(!away || Math.random() < 0.35), away ? between(550, 1500) : between(1200, 3800));
    };
    blinks = setTimeout(blink, between(600, 1600));
    looks = setTimeout(() => look(true), between(1000, 2200));
    const eye = pupil.current;
    return () => { clearTimeout(blinks); clearTimeout(looks); if (eye) eye.style.transform = ""; };
  }, [fired]);
  return (
    <button type="button" className={"agent-eye" + (fired ? " zap" : "")} aria-label="The agent's eye" onClick={() => setFired((now) => now ?? beams())}>
      <svg width={size} height={size} {...drawn}>
        <clipPath id={inside}><path d={LIDS} /></clipPath>
        <path strokeWidth={1.5} d={OUTLINE} />
        <g ref={lids} className="eye-lids" strokeWidth={1.3}>
          <path className="eye-white" d={LIDS} />
          <g clipPath={`url(#${inside})`}><g ref={pupil} className="eye-pupil"><path d={PUPIL} fill="currentColor" stroke="none" /></g></g>
        </g>
        {fired && <g className="eye-beams">{fired.map(({ wait, wide, ...line }, i) => <g key={i}>
          <line {...line} pathLength={1} className="glow" style={{ animationDelay: wait + "ms" }} />
          <line {...line} pathLength={1} strokeWidth={wide ? 0.7 : 0.4} style={{ animationDelay: wait + "ms" }} />
        </g>)}</g>}
      </svg>
    </button>
  );
}
