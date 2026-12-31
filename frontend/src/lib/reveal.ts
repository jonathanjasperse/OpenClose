/**
 * Word-by-word generation effects.
 *
 * A reply (and the model's thoughts) stream in a token at a time, and the
 * whole body is re-rendered on every token. Rebuilding the DOM each time
 * would restart — or silently drop — the pop-in animation, so instead we
 * patch the DOM that is already on screen: text that has been shown is left
 * alone and only the newly arrived words get wrapped in a span that scales
 * in, overshoots its final size a touch, then rebounds into place.
 */

/** A run of word-ish characters: letters, digits, and inner ' - _ . */
const WORD = /[\p{L}\p{N}][\p{L}\p{N}'’_-]*/gu;

/** Wrapper that keeps a text node's place in the tree while it grows. */
const TXT = "gen-txt";

const isTxt = (n: Node) => n.nodeType === 1 && (n as Element).classList.contains(TXT);

/**
 * Appends the part of `text` that isn't on screen yet. Already rendered
 * words are never touched, so their animation keeps running.
 */
export function appendWords(box: HTMLElement, text: string, animate = true) {
  const shown = box.textContent ?? "";
  if (text.startsWith(shown)) {
    if (text.length > shown.length) appendRuns(box, text.slice(shown.length), animate);
    return;
  }
  // The text changed somewhere in the middle (rare, e.g. a new message
  // reusing the node). Keep the shared start and redo the tail.
  let same = 0;
  const max = Math.min(shown.length, text.length);
  while (same < max && shown.charCodeAt(same) === text.charCodeAt(same)) same++;
  while (box.firstChild) box.removeChild(box.firstChild);
  if (same) box.textContent = text.slice(0, same);
  appendRuns(box, text.slice(same), animate);
}

/** Splits `text` into plain runs and animated word spans. */
function appendRuns(box: HTMLElement, text: string, animate: boolean) {
  if (!text) return;
  if (!animate) {
    box.appendChild(document.createTextNode(text));
    return;
  }
  let last = 0;
  let n = 0;
  for (const m of text.matchAll(WORD)) {
    const i = m.index ?? 0;
    if (i > last) box.appendChild(document.createTextNode(text.slice(last, i)));
    const word = document.createElement("span");
    word.className = "gen-word";
    word.textContent = m[0];
    // A short cascade when a whole burst of words arrives at once.
    word.style.animationDelay = `${Math.min(n++ * 8, 120)}ms`;
    box.appendChild(word);
    last = i + m[0].length;
  }
  if (last < text.length) box.appendChild(document.createTextNode(text.slice(last)));
}

/** Renders markdown `html` into `root`, animating only the new words. */
export function streamHtml(root: HTMLElement, html: string) {
  const tpl = document.createElement("template");
  tpl.innerHTML = html;
  syncChildren(root, tpl.content);
}

function syncNode(live: Node, next: Node): boolean {
  if (next.nodeType === 3) {
    // Our text wrapper always lines up with one text node of the new render.
    if (!isTxt(live)) return false;
    appendWords(live as HTMLElement, (next as Text).data, true);
    return true;
  }
  if (next.nodeType === 1) {
    if (live.nodeType !== 1 || isTxt(live)) return false;
    const a = live as Element;
    const b = next as Element;
    if (a.tagName !== b.tagName) return false;
    // SVG text can't contain the HTML spans used for arriving words.
    if (a.localName === "svg") {
      if (!a.isEqualNode(b)) a.replaceWith(b.cloneNode(true));
      return true;
    }
    // The reader may be using a calculator already, so it stays as it is.
    if (a.classList.contains("calc")) {
      if (a.getAttribute("data-block") !== b.getAttribute("data-block")) a.replaceWith(b.cloneNode(true));
      return true;
    }
    syncAttrs(a, b);
    syncChildren(a, b);
    return true;
  }
  if (next.nodeType === 8) return live.nodeType === 8;
  return false;
}

function syncChildren(live: Node, next: Node) {
  const a = Array.from(live.childNodes);
  const b = Array.from(next.childNodes);
  let i = 0;
  while (i < a.length && i < b.length && syncNode(a[i], b[i])) i++;
  for (let j = a.length - 1; j >= i; j--) a[j].remove();
  for (let j = i; j < b.length; j++) live.appendChild(importNode(b[j], true));
}

function syncAttrs(live: Element, next: Element) {
  for (const at of Array.from(live.attributes)) {
    if (!next.hasAttribute(at.name)) live.removeAttribute(at.name);
  }
  for (const at of Array.from(next.attributes)) {
    if (live.getAttribute(at.name) !== at.value) live.setAttribute(at.name, at.value);
  }
}

/** Clones a node of the new render, wrapping its words so they pop in. */
function importNode(n: Node, animate: boolean): Node {
  if (!animate) return n.cloneNode(true);
  if (n.nodeType === 3) {
    const box = document.createElement("span");
    box.className = TXT;
    appendRuns(box, (n as Text).data, true);
    return box;
  }
  if (n.nodeType === 1) {
    if ((n as Element).classList.contains("calc")) return n.cloneNode(true);
    const el = (n as Element).cloneNode(false) as Element;
    // Chrome inside the text (copy buttons, icons) shouldn't pop in.
    const kid = !/^(BUTTON|SVG)$/i.test((n as Element).tagName);
    for (const c of Array.from(n.childNodes)) el.appendChild(importNode(c, kid));
    return el;
  }
  return n.cloneNode(true);
}
