// The browser in the side panel. It shows only pages on this computer: the
// app's own page allows no others in a frame (see index.html), and the frame
// is a separate site, so what it shows can't reach the app.
import { useCallback, useEffect, useRef, useState } from "react";
import type { Site } from "../lib/types";
import { api, errText } from "../lib/api";
import { IChevron, IExternal, IEye, IGlobe, IRedo, IWarn } from "./Icons";

const short = (url: string) => url.replace(/^https?:\/\//, "").replace(/\/$/, "");

export function BrowserPane({ active, chatId, working, printed, show, onPage }: {
  active: boolean; chatId: string | null; working: boolean;
  /** Addresses the terminals printed. */
  printed: string[];
  /** A page to open now, from a link in a terminal. */
  show: { url: string; n: number } | null;
  /** The page it shows, or "". */
  onPage?: (url: string) => void;
}) {
  const [view, setView] = useState<"start" | "page" | "ai">("start");
  const [page, setPage] = useState<{ site: Site; n: number } | null>(null);
  const [address, setAddress] = useState("");
  const [problem, setProblem] = useState("");
  const [checking, setChecking] = useState(false);
  const [sites, setSites] = useState<Site[] | null>(null);
  const ai = useAIBrowser(chatId, active && working && view !== "page");
  const ask = useRef(0);

  const go = useCallback(async (to: string) => {
    const mine = ++ask.current;
    setAddress(short(to));
    setProblem("");
    setChecking(true);
    setView("page");
    try {
      const site = await api.checkSite(to);
      if (mine !== ask.current) return;
      setAddress(short(site.url));
      setPage({ site, n: Date.now() });
    } catch (e) {
      if (mine !== ask.current) return;
      setPage(null);
      setProblem(errText(e));
    }
    setChecking(false);
  }, []);
  useEffect(() => { if (show) go(show.url); }, [show, go]);

  // The start page lists what is running, and keeps the list fresh.
  const looking = active && view === "start";
  useEffect(() => {
    if (!looking) return;
    let on = true, timer = 0;
    const look = () => api.localSites(chatId ?? "", printed).then((l) => on && setSites(l ?? [])).catch(() => on && setSites([]))
      .finally(() => { if (on) timer = window.setTimeout(look, 4000); });
    look();
    return () => { on = false; clearTimeout(timer); };
  }, [looking, chatId, printed]);

  const outside = view === "page" && page ? page.site.url : "";
  useEffect(() => onPage?.(outside), [outside, onPage]);
  return (
    <div className="pane" hidden={!active}>
      <form className="pane-bar" onSubmit={(e) => { e.preventDefault(); if (address.trim()) go(address); }}>
        <button type="button" className="tb-btn" disabled={view === "start"} title="Back to what's running" aria-label="Back to what's running"
          onClick={() => { ask.current++; setChecking(false); setView("start"); }}><IChevron size={16} style={{ transform: "rotate(90deg)" }} /></button>
        <button type="button" className="tb-btn" disabled={!outside && !problem} title="Load the page again" aria-label="Load the page again" onClick={() => go(outside || address)}><IRedo size={14} /></button>
        <input className="pane-address" value={address} onChange={(e) => setAddress(e.target.value)} onFocus={(e) => e.target.select()}
          placeholder="localhost:3000" aria-label="Address of a page on this computer" spellCheck={false} autoComplete="off" />
        <button type="button" className="tb-btn" disabled={!outside} title="Open in your web browser" aria-label="Open in your web browser" onClick={() => api.openURL(outside)}><IExternal size={14} /></button>
      </form>
      {/* The page stays loaded while the start page is up. */}
      {page && !page.site.refuses && <iframe key={page.n} className="pane-page" hidden={view !== "page" || checking || !!problem} src={page.site.url}
        title={page.site.title || "Page on this computer"} sandbox="allow-scripts allow-same-origin allow-forms allow-modals allow-downloads allow-pointer-lock" />}
      {view === "page" && checking && <div className="pane-note">Opening {address}…</div>}
      {view === "page" && !checking && problem && <div className="pane-note"><IWarn size={18} /><p>{problem}</p>
        <button className="btn small" onClick={() => go(address)}>Try again</button></div>}
      {view === "page" && !checking && !problem && page?.site.refuses && <div className="pane-note"><IWarn size={18} />
        <p>This page doesn't allow itself to be shown inside another window. Open it in your web browser instead.</p>
        <button className="btn small" onClick={() => api.openURL(page.site.url)}><IExternal size={13} /> Open in your web browser</button></div>}
      {view === "ai" && <div className="pane-ai">
        <div className="pane-caption"><IEye size={14} /> <span>{ai.open ? "The AI's browser, live" : "The last page the AI looked at. Its browser closed when the reply ended."}</span> <b>{short(ai.url)}</b></div>
        {ai.image && <img src={ai.image} alt="What the AI's browser shows" />}
      </div>}
      {view === "start" && <div className="pane-start">
        {ai.image && <>
          <span className="label">The AI's browser</span>
          <button className="ai-card" onClick={() => setView("ai")}>
            <img src={ai.image} alt="What the AI's browser shows" />
            <span><b>{short(ai.url) || "A page"}</b><small>{ai.open ? "Open now. The AI is testing its work here." : "Closed when the reply ended."}</small></span>
          </button>
        </>}
        <span className="label">Running on this computer</span>
        {sites === null ? <p className="muted">Looking…</p> : sites.length === 0
          ? <p className="muted">Nothing yet. Start your app in a terminal here, or type its address above, and it shows up in this list.</p>
          : sites.map((s) => <div key={s.url} className="site-line">
            <button className="site-row" onClick={() => go(s.url)}>
              <IGlobe size={16} /><span><b>{s.title || short(s.url)}</b><small>{short(s.url)}{s.ai && " · started by the AI"}</small></span>
            </button>
            {s.ai && <button className="btn small" title="Stop this app. It runs until you stop it or close OpenClose."
              onClick={() => api.stopSite(s.url).then(() => setSites((l) => l && l.filter((x) => x.url !== s.url))).catch(() => {})}>Stop</button>}
          </div>)}
      </div>}
    </div>
  );
}

/** Pictures of the AI's browser while someone is looking and it is working.
 *  The last one is kept until the next reply opens a page. */
function useAIBrowser(chatId: string | null, watching: boolean) {
  const [shot, setShot] = useState({ chat: chatId, open: false, url: "", image: "" });
  useEffect(() => {
    if (!watching || !chatId) {
      setShot((s) => (s.open ? { ...s, open: false } : s));
      return;
    }
    let on = true, timer = 0, have = 0;
    const look = async () => {
      try {
        const s = await api.watchBrowser(chatId, have);
        if (!on) return;
        if (s.image) have = s.n;
        setShot((was) => (s.image ? { chat: chatId, open: true, url: s.url, image: s.image }
          : was.open !== s.open || (s.open && was.url !== s.url) ? { ...was, open: s.open, url: s.url || was.url } : was));
      } catch { /* the reply has just ended */ }
      if (on) timer = window.setTimeout(look, 250);
    };
    look();
    return () => { on = false; clearTimeout(timer); };
  }, [chatId, watching]);
  return shot.chat === chatId ? shot : { open: false, url: "", image: "" };
}
