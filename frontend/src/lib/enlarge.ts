// Shows a diagram as large as the window allows. Two fingers make it larger or
// smaller. A dialog closes with Esc by itself, and the phone's back button
// closes it through closeEnlarged.
export function enlarge(target: Element): boolean {
  const figure = target.closest("figure.diagram");
  if (!figure || !getSelection()?.isCollapsed) return false;
  // Of the two layouts, the one that comes out larger.
  let best: { svg: SVGElement; w: number; h: number; fit: number } | undefined;
  for (const svg of figure.querySelectorAll("svg")) {
    const w = Number(svg.getAttribute("width")), h = Number(svg.getAttribute("height"));
    const fit = Math.min((innerWidth - 56) / w, (innerHeight - 56) / h, 2);
    if (!best || fit > best.fit) best = { svg, w, h, fit };
  }
  if (!best) return false;
  // Never so small that it can't be read: a very large one moves by
  // scrolling or dragging instead.
  const { w, h, fit } = best, box = document.createElement("dialog"), svg = best.svg.cloneNode(true) as SVGElement;
  let scale = Math.max(fit, 0.9);
  const size = () => {
    svg.setAttribute("width", String(Math.round(w * scale)));
    svg.setAttribute("height", String(Math.round(h * scale)));
  };
  size();
  // It stays the size the fingers leave it at, and what is between them stays
  // between them. One finger moves it, by scrolling.
  let from: { gap: number; scale: number; x: number; y: number } | undefined;
  const pinch = (e: TouchEvent) => {
    if (e.touches.length !== 2) { from = undefined; return; }
    e.preventDefault();
    const [a, b] = e.touches, gap = Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY) || 1;
    const x = (a.clientX + b.clientX) / 2, y = (a.clientY + b.clientY) / 2;
    if (!from) { from = { gap, scale, x, y }; return; }
    const was = svg.getBoundingClientRect(), across = (from.x - was.left) / was.width, down = (from.y - was.top) / was.height;
    scale = Math.min(6, Math.max(fit, from.scale * gap / from.gap));
    size();
    const now = svg.getBoundingClientRect();
    box.scrollLeft += now.left + across * now.width - x;
    box.scrollTop += now.top + down * now.height - y;
    from.x = x; from.y = y;
  };
  for (const kind of ["touchstart", "touchmove", "touchend", "touchcancel"] as const) box.addEventListener(kind, pinch, { passive: false });
  box.className = "enlarged";
  box.setAttribute("aria-label", figure.getAttribute("aria-label") ?? "Diagram");
  box.append(svg);
  box.onclick = () => box.close();
  box.onclose = () => box.remove();
  document.body.append(box);
  box.showModal();
  return true;
}

export function closeEnlarged(): boolean {
  const box = document.querySelector<HTMLDialogElement>("dialog.enlarged");
  box?.close();
  return !!box;
}
