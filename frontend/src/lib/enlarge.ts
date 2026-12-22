// Shows a diagram as large as the window allows. A dialog closes with Esc by
// itself, and the phone's back button closes it through closeEnlarged.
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
  const scale = Math.max(best.fit, 0.9), box = document.createElement("dialog"), svg = best.svg.cloneNode(true) as SVGElement;
  svg.setAttribute("width", String(Math.round(best.w * scale)));
  svg.setAttribute("height", String(Math.round(best.h * scale)));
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
