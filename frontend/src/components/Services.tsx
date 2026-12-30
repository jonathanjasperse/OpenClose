import { useCallback, useEffect, useMemo, useState } from "react";
import type { AIConnection, AIServices, Settings } from "../lib/types";
import { api, errText, on } from "../lib/api";
import { Dialog } from "./Dialog";
import { Toggle } from "./Glow";
import { ICloud, IExternal, IPlus, IWarn } from "./Icons";
import { Confirm } from "./Popover";

const GUIDE = "https://github.com/jonathanjasperse/OpenClose#ai-models-elsewhere";
const LENGTHS = [0, 16384, 32768, 65536, 131072, 262144];
const k = (n: number) => (n >= 1e6 ? `${Math.round(n / 1e5) / 10}M` : `${Math.round(n / (n % 1000 ? 1024 : 1000))}K`);

/** Which of the models a server or service has are in the model menu. */
function ModelsDialog({ c, isNew, close, onError }: { c: AIConnection; isNew: boolean; close: () => void; onError: (m: string) => void }) {
  const [shown, setShown] = useState(() => new Set(c.models.filter((m) => m.shown).map((m) => m.id)));
  const [find, setFind] = useState("");
  // Those chosen come first, in a list that can hold hundreds.
  const all = useMemo(() => [...c.models.filter((m) => m.shown), ...c.models.filter((m) => !m.shown)], [c]);
  const words = find.toLowerCase().split(/\s+/).filter(Boolean);
  const list = all.filter((m) => words.every((w) => `${m.name} ${m.id}`.toLowerCase().includes(w)));
  const save = () => { api.showAIModels(c.id, [...shown]).catch((e) => onError(errText(e))); close(); };
  return <Dialog title={isNew ? `${c.name} is connected` : `Models of ${c.name}`} close={close}>
    <p>Choose which ones to show in the model menu.</p>
    {all.length > 10 && <input className="field" value={find} autoFocus placeholder={`Search ${all.length} models`} aria-label="Search models" onChange={(e) => setFind(e.target.value)} />}
    <div className="service-models">
      {list.slice(0, 200).map((m) => <label key={m.id}>
        <input type="checkbox" checked={shown.has(m.id)} onChange={(e) => {
          const next = new Set(shown);
          if (e.target.checked) next.add(m.id); else next.delete(m.id);
          setShown(next);
        }} />
        <span>{m.name}<small>{[m.context ? `${k(m.context)} tokens` : "", m.vision ? "sees pictures" : "", m.noTools ? "can't use tools, so not for coding or agent mode" : ""].filter(Boolean).join(" · ")}</small></span>
      </label>)}
      {!list.length && <p className="fine">No model matches.</p>}
    </div>
    <div className="modal-actions"><button className="btn primary" onClick={save}>{shown.size ? "Done" : "Done, show none"}</button></div>
  </Dialog>;
}

/** Adds a server or service, or changes one. The key goes one way: it is typed
 *  here and never comes back. */
function ServiceDialog({ services, old, close, onSaved }: { services: AIServices; old?: AIConnection; close: () => void; onSaved: (c: AIConnection) => void }) {
  const [kind, setKind] = useState(old?.kind ?? "");
  const [name, setName] = useState(old?.name ?? "");
  const [address, setAddress] = useState(old?.address ?? "");
  const [key, setKey] = useState("");
  const [context, setContext] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const s = services.kinds.find((x) => x.kind === kind);
  const server = kind === "server";

  if (!s) {
    return <Dialog title="Add a server or service" close={close}>
      <div className="service-kinds">
        {services.kinds.map((x) => <button key={x.kind} className={x.typed ? "wide" : ""} onClick={() => setKind(x.kind)}>
          <b>{x.name}</b>{x.typed && <small>{x.kind === "server" ? "A computer of yours that runs llama.cpp, vLLM, SGLang, TensorRT-LLM, Ollama or LM Studio" : "Any other that works with OpenAI's chat completions"}</small>}
        </button>)}
      </div>
    </Dialog>;
  }

  const typed = s.typed;
  const ready = typed ? !!address.trim() : !!key.trim() || !!old?.hasKey;
  const save = async () => {
    setError("");
    setBusy(true);
    try { onSaved(await api.saveAIService({ id: old?.id ?? "", kind, name, address, key, context })); }
    catch (e) { setError(errText(e)); setBusy(false); }
  };
  return <Dialog title={old ? `Change ${old.name}` : server ? "Connect your server" : `Connect ${s.name}`} close={() => { if (!busy) close(); }}>
    {server ? <p>Start the AI program on that computer so that it listens to other computers, with a key. Then connect both computers with Tailscale. <button className="link" onClick={() => api.openURL(GUIDE)}>How to set it up</button></p>
      : typed ? <p>For any service that works with OpenAI's chat completions.</p>
      : <p>You need a key from {s.name}. <button className="link" onClick={() => api.openURL(s.keyPage)}>Make one on its website</button>, then paste it here. A subscription to its app is often separate and doesn't cover this.</p>}
    <form onSubmit={(e) => { e.preventDefault(); if (!busy && ready) save(); }}>
      {typed && <><label className="field-label" htmlFor="ai-address">Address</label>
        <input id="ai-address" className="field" value={address} disabled={busy} autoFocus autoComplete="off" spellCheck={false}
          placeholder={server ? "100.101.102.103:8080" : "https://api.example.com/v1"} onChange={(e) => setAddress(e.target.value)} /></>}
      <label className="field-label" htmlFor="ai-key">{server ? "Key, if the server has one" : "Key"}</label>
      <input id="ai-key" className="field" type="password" value={key} disabled={busy} autoFocus={!typed} autoComplete="off"
        placeholder={old?.hasKey ? "Leave empty to keep the one you have" : ""} onChange={(e) => setKey(e.target.value)} />
      {typed && <div className="two-fields">
        <label className="field-label" htmlFor="ai-name">Name</label>
        <label className="field-label" htmlFor="ai-length" title="How many tokens a conversation can have. Most servers say it themselves.">Context, if it doesn't say</label>
        <input id="ai-name" className="field" value={name} disabled={busy} autoComplete="off" placeholder={server ? "e.g. DGX Spark" : "e.g. My service"} onChange={(e) => setName(e.target.value)} />
        <select id="ai-length" className="field" value={context} disabled={busy} onChange={(e) => setContext(+e.target.value)}>
          {LENGTHS.map((n) => <option key={n} value={n}>{n ? k(n) : "Auto"}</option>)}
        </select>
      </div>}
      {error && <div className="note" role="alert"><IWarn size={14} /> {error}</div>}
      <p className="fine">{server ? "Without encryption OpenClose only connects over Tailscale or your home network."
        : typed ? "The service may charge you, and its own privacy rules apply." : `${s.name} charges you for what you use, and its own privacy rules apply. Coding sends a lot of text, so set a spending limit there.`} The key is kept locked on this computer, and neither the AI nor the phone can see it.</p>
      <div className="modal-actions">
        {!old && <button type="button" className="btn ghost" disabled={busy} onClick={() => { setKind(""); setError(""); setKey(""); }}>Back</button>}
        <button className="btn primary" disabled={busy || !ready}>{busy ? "Checking…" : old ? "Check and save" : "Connect"}</button>
      </div>
    </form>
  </Dialog>;
}

/** AI models that run elsewhere: the switch, and what the user connected. */
export function ServicesSection({ settings: s, save, onError }: { settings: Settings; save: (patch: Partial<Settings>) => void; onError: (m: string) => void }) {
  const [services, setServices] = useState<AIServices>();
  const [edit, setEdit] = useState<AIConnection | "new">();
  const [models, setModels] = useState<{ c: AIConnection; isNew: boolean }>();
  const [remove, setRemove] = useState<AIConnection>();
  const load = useCallback(() => { api.aiServices().then(setServices).catch(() => {}); }, []);
  useEffect(() => { load(); return on("remote", load); }, [load]);
  const about = (c: AIConnection) => {
    const shown = c.models.filter((m) => m.shown).length;
    return `${c.kind === "server" || c.kind === "other" ? `${c.address.replace(/^https?:\/\//, "").replace(/\/v1$/, "")} · ` : ""}${shown} of ${c.models.length} model${c.models.length === 1 ? "" : "s"} in the menu`;
  };
  return <div className="section" id="ai-elsewhere">
    <span className="label">AI models elsewhere</span>
    <div className="card">
      <div className="setting">
        <div><div className="t">Use AI models that run elsewhere</div><div className="d">On a server of your own, such as a computer with stronger graphics cards, or at an online service like Claude, GPT or Gemini that you have a key for. Everything in a chat with such a model is sent there: your messages and files, the project files and results it asks for, and what the AI remembers about you. Off, everything runs on this computer.</div></div>
        <Toggle on={!!s.remoteModels} onChange={(v) => save({ remoteModels: v })} label="Use AI models that run elsewhere" />
      </div>
      {s.remoteModels && services?.list.map((c) => <div className="setting" key={c.id}>
        <div><div className="t"><ICloud size={15} /> {c.name}</div><div className="d">{about(c)}</div></div>
        <div className="service-buttons">
          <button className="btn small" onClick={() => setModels({ c, isNew: false })}>Models…</button>
          <button className="btn small" onClick={() => setEdit(c)}>Change…</button>
          <button className="btn small" onClick={() => setRemove(c)}>Remove</button>
        </div>
      </div>)}
      {s.remoteModels && services && <div className="setting">
        <div className="d">{services.list.length ? "Up to 4 chats at once can use each of them. Your files, commands and the undo history stay on this computer." : "Nothing is connected yet."}</div>
        <button className="btn small primary" onClick={() => setEdit("new")}><IPlus size={14} /> Add a server or service…</button>
      </div>}
    </div>
    {edit && services && <ServiceDialog services={services} old={edit === "new" ? undefined : edit} close={() => setEdit(undefined)}
      onSaved={(c) => { setModels({ c, isNew: edit === "new" }); setEdit(undefined); load(); }} />}
    {models && <ModelsDialog c={models.c} isNew={models.isNew} close={() => { setModels(undefined); load(); }} onError={onError} />}
    {remove && <Confirm title={`Remove ${remove.name}?`} confirmLabel="Remove"
      body={<>This forgets its address and key on this computer. Your chats stay. {remove.hasKey && "To make the key useless everywhere, also delete it where you made it."}</>}
      onCancel={() => setRemove(undefined)}
      onConfirm={() => { const c = remove; setRemove(undefined); api.removeAIService(c.id).catch((e) => onError(errText(e))).finally(load); }} />}
  </div>;
}
