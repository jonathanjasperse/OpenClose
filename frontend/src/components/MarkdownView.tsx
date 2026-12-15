// A markdown file shown as a finished page, the way GitHub shows it: the
// code editor's reading view. Links to other files in the project open them,
// links to headings jump there, and web links open in the web browser.
// Pictures come from the project only; nothing is fetched from the web.
import { useEffect, useMemo, useRef, type MouseEvent as ClickEvent } from "react";
import { editorApi } from "../lib/api";
import { projectPath, renderDocument } from "../lib/markdown";

// Pictures already loaded, by their path in the project: a data URL, or ""
// when the file isn't a picture.
const pictures = new Map<string, string>();

export function MarkdownView({ text, path, visible, isFile, onOpen, onError }: {
  text: string;
  path: string;
  visible: boolean;
  /** Whether a path is a file in the project the editor can open. */
  isFile: (path: string) => boolean;
  onOpen: (path: string) => void;
  onError: (message: string) => void;
}) {
  const html = useMemo(() => renderDocument(text, path), [text, path]);
  const box = useRef<HTMLDivElement>(null);

  // Loads the project's pictures into the page.
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    let live = true;
    const show = (img: HTMLImageElement, src: string) => {
      if (src) { img.src = src; return; }
      const note = document.createElement("span");
      note.className = "md-remote";
      note.textContent = img.alt || "Picture";
      img.replaceWith(note);
    };
    for (const img of el.querySelectorAll<HTMLImageElement>("img[data-src]")) {
      const p = img.dataset.src ?? "";
      if (pictures.has(p)) { show(img, pictures.get(p)!); continue; }
      editorApi.read(p).then((v) => {
        const src = v.kind === "picture" ? v.picture ?? ""
          : v.kind === "text" && /\.svg$/i.test(p) ? "data:image/svg+xml;charset=utf-8," + encodeURIComponent(v.text ?? "")
          : "";
        if (pictures.size > 200) pictures.clear();
        pictures.set(p, src);
        if (live) show(img, src);
      }).catch(() => { if (live) show(img, ""); });
    }
    return () => { live = false; };
  }, [html]);

  const jump = (slug: string) => {
    const at = box.current?.querySelector(`[data-anchor="${CSS.escape(slug.toLowerCase())}"]`);
    if (at) at.scrollIntoView({ block: "start" });
  };

  const click = (e: ClickEvent) => {
    const link = (e.target as HTMLElement).closest("a");
    if (!link) return;
    e.preventDefault();
    const href = link.getAttribute("href") ?? "";
    if (!href) return;
    if (href.startsWith("#")) { jump(decodeURIComponent(href.slice(1))); return; }
    if (/^https?:/i.test(href)) { editorApi.openLink(href); return; }
    if (/^(?:[a-z][a-z0-9+.-]*:|\/\/)/i.test(href)) return; // mail and other kinds of link
    const target = projectPath(path, href);
    if (target && isFile(target)) onOpen(target);
    else onError("That link doesn't lead to a file in this project.");
  };

  return (
    <div className="md-scroll" style={{ display: visible ? undefined : "none" }} tabIndex={-1}>
      <article className="md-doc" ref={box} onClick={click} dangerouslySetInnerHTML={{ __html: html }} />
    </div>
  );
}
