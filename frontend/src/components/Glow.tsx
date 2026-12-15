import { useCallback, type HTMLAttributes, type ReactNode } from "react";

/** Card whose border lights up (white) only around the mouse pointer. */
export function GlowCard({
  children, className = "", onClick, ...rest
}: HTMLAttributes<HTMLDivElement> & { children: ReactNode }) {
  const move = useCallback((e: React.MouseEvent<HTMLDivElement>) => {
    const r = e.currentTarget.getBoundingClientRect();
    e.currentTarget.style.setProperty("--mx", `${e.clientX - r.left}px`);
    e.currentTarget.style.setProperty("--my", `${e.clientY - r.top}px`);
  }, []);
  return (
    <div
      {...rest}
      className={`glow ${onClick ? "clickable" : ""} ${className}`}
      onMouseMove={move}
      onClick={onClick}
      role={onClick ? "button" : undefined}
      tabIndex={onClick ? 0 : undefined}
      onKeyDown={onClick ? (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); onClick(e as any); } } : undefined}
    >
      {children}
    </div>
  );
}

export function Tip({ children, tip, align = "center" }: { children: ReactNode; tip: ReactNode; align?: "center" | "right" }) {
  return (
    <span className="tip-wrap">
      {children}
      <span className={`tip ${align === "right" ? "right" : ""}`} role="tooltip">{tip}</span>
    </span>
  );
}

export function Toggle({ on, onChange, label }: { on: boolean; onChange: (v: boolean) => void; label: string }) {
  return <button className={`toggle ${on ? "on" : ""}`} aria-pressed={on} aria-label={label} onClick={() => onChange(!on)} />;
}
