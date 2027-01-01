import { AgentSection, AppsSection } from "./Agent";
import { ServicesSection } from "./Services";
import { AndroidSetting } from "./Android";
import { DocsSection } from "./Docs";
import { UpdateSetting } from "./Update";
import { MemorySection } from "./Memory";
import { useEffect, useMemo, useState } from "react";
import type { DataUsage, DownloadProgress, Hardware, LibFile, ModelInfo, Settings, UpdateInfo } from "../lib/types";
import { api, errText } from "../lib/api";
import { gb, memGB, size, when } from "../lib/format";
import { GlowCard, Tip, Toggle } from "./Glow";
import { IBrain, ICheck, IDownload, IExternal, IEye, IFolder, ILibrary, IPlus, ISave, ISearch, ITrash, IWarn, fileIcon } from "./Icons";
import { Confirm } from "./Popover";
import { DownloadBar, Power, hardwareLine, pickName, withStrata } from "./Welcome";

/* ------------------------------------------------------------------ Library */

type Filter = "all" | "image" | "document" | "sheet" | "created";

export function LibraryPage({ onImage, onError }: { onImage: (src: string) => void; onError: (m: string) => void }) {
  const [files, setFiles] = useState<LibFile[]>([]);
  const [filter, setFilter] = useState<Filter>("all");
  const [q, setQ] = useState("");
  const [confirm, setConfirm] = useState<LibFile | null>(null);
  const load = () => api.library().then((l) => setFiles(l ?? [])).catch(() => setFiles([]));
  useEffect(() => { load(); }, []);

  const shown = useMemo(() => files.filter((f) => {
    if (filter === "created" && f.origin !== "created") return false;
    if (filter !== "all" && filter !== "created" && f.kind !== filter) return false;
    return !q || f.name.toLowerCase().includes(q.toLowerCase());
  }), [files, filter, q]);

  const act = (p: Promise<unknown>) => p.catch((e) => onError(errText(e)));

  return (
    <div className="scroll">
      <div className="page fade-in">
        <div className="page-head">
          <div>
            <h1>Library</h1>
            <p>Every file you've shared and every file the AI made for you, in one place.</p>
          </div>
        </div>
        <div className="toolbar">
          <div className="seg">
            {([["all", "All"], ["image", "Pictures"], ["document", "Documents"], ["sheet", "Spreadsheets"], ["created", "Made by AI"]] as [Filter, string][])
              .map(([k, l]) => <button key={k} className={filter === k ? "on" : ""} onClick={() => setFilter(k)}>{l}</button>)}
          </div>
          <div className="search-box"><ISearch size={16} /><input placeholder="Search files" value={q} onChange={(e) => setQ(e.target.value)} /></div>
        </div>
        {shown.length === 0 ? (
          <div className="empty-state">
            <ILibrary size={34} />
            <h3>{files.length ? "Nothing matches" : "Your library is empty"}</h3>
            <div>{files.length ? "Try a different filter or search." : "Files you attach to chats and spreadsheets the AI creates will show up here."}</div>
          </div>
        ) : (
          <div className="lib-grid">
            {shown.map((f) => (
              <GlowCard key={f.id} className="lib-card">
                <div className="thumb" onClick={() => f.kind === "image" ? onImage(`/files/${f.id}`) : act(api.openFile(f.id))} style={{ cursor: "pointer" }}>
                  {f.kind === "image" ? <img src={f.preview || `/files/${f.id}`} alt="" loading="lazy" /> : <span className="muted">{fileIcon(f.kind, 40)}</span>}
                </div>
                <div className="info">
                  <b title={f.name}>{f.name}</b>
                  <span>{f.origin === "created" ? "Made by AI" : f.origin === "found" ? "Found by the agent" : "Shared by you"} · {size(f.size)} · {when(f.created)}</span>
                </div>
                <div className="acts">
                  <Tip tip="Open"><button className="icon-btn" onClick={() => act(api.openFile(f.id))} aria-label="Open"><IExternal size={16} /></button></Tip>
                  <Tip tip="Show in folder"><button className="icon-btn" onClick={() => act(api.revealFile(f.id))} aria-label="Show in folder"><IFolder size={16} /></button></Tip>
                  <Tip tip="Save a copy"><button className="icon-btn" onClick={() => act(api.saveFileAs(f.id))} aria-label="Save a copy"><ISave size={16} /></button></Tip>
                  <span style={{ flex: 1 }} />
                  <Tip tip="Delete" align="right"><button className="icon-btn" onClick={() => setConfirm(f)} aria-label="Delete"><ITrash size={16} /></button></Tip>
                </div>
              </GlowCard>
            ))}
          </div>
        )}
      </div>
      {confirm && (
        <Confirm title="Delete this file?" body={<>“{confirm.name}” will be removed from your library{confirm.origin !== "created" ? " (your original file is not touched)" : ""}.</>}
          onCancel={() => setConfirm(null)}
          onConfirm={() => { act(api.deleteFile(confirm.id).then(load)); setConfirm(null); }} />
      )}
    </div>
  );
}

/* ------------------------------------------------------------------ Models */

/** Badges that are only an icon, with their meaning shown on hover. */
function Thinks() {
  return <Tip tip="Thinks step by step"><span className="pill icon" aria-label="Thinks step by step"><IBrain size={14} /></span></Tip>;
}

/** Opens the page the model is downloaded from, on Hugging Face. */
function HuggingFace({ repo }: { repo: string }) {
  const tip = "Open its page on Hugging Face";
  return <Tip tip={tip}><button className="pill icon link" aria-label={tip} onClick={() => api.openURL(`https://huggingface.co/${repo}`)}><IExternal size={14} /></button></Tip>;
}

function SeesPictures() {
  return <Tip tip="Sees pictures"><span className="pill icon" aria-label="Sees pictures"><IEye size={14} /></span></Tip>;
}

function Caution({ text }: { text: string }) {
  return <Tip tip={text}><span className="pill icon caution" aria-label={text}><IWarn size={14} /></span></Tip>;
}

export function ModelsPage({
  models, hardware, downloads, defaultId, onDownload, onCancel, onDelete, onDefault, onAddOwn, onLoad, onHelper, onStrata,
}: {
  models: ModelInfo[]; hardware: Hardware; downloads: Record<string, DownloadProgress>; defaultId: string;
  onDownload: (id: string) => void; onCancel: (id: string) => void; onDelete: (id: string) => void; onDefault: (id: string) => void;
  /** Let the user pick a model file that is already on their computer. */
  onAddOwn: () => Promise<void>;
  onLoad: (id: string) => void;
  /** Download a helper file offered for a model file the user added:
   *  "vision" for its picture reader, "draft" for its MTP file. */
  onHelper: (id: string, role: "vision" | "draft") => void;
  /** Download Strata, the engine that is faster with this model here. */
  onStrata: (id: string) => void;
}) {
  const faster = (m: ModelInfo) => !!m.strata && (
    <button className="btn small primary" title="Strata is an engine made for models like this one on a graphics card like yours. Part of it is downloaded when the model first starts."
      onClick={() => onStrata(m.model.id)}><IDownload size={14} /> Faster engine · {gb(m.strata)}</button>
  );
  const [confirm, setConfirm] = useState<ModelInfo | null>(null);
  const [adding, setAdding] = useState(false);
  const g = (hardware.gpus ?? []).filter((x) => x.discrete).sort((a, b) => b.vram - a.vram)[0];
  const ready = models.filter((m) => !m.model.custom);
  const own = models.filter((m) => m.model.custom);
  const addOwn = async () => {
    setAdding(true);
    try { await onAddOwn(); } finally { setAdding(false); }
  };
  return (
    <div className="scroll">
      <div className="page fade-in">
        <div className="page-head">
          <div>
            <h1>AI models</h1>
            <p>Models are the "brains" and they run on your computer. Bigger ones are smarter but need more memory.</p>
          </div>
        </div>
        <GlowCard className="hw-card">
          <div className="fact"><div className="k">Your computer</div><div className="v">{hardwareLine(hardware) || "—"}</div></div>
          <div className="fact"><div className="k">Memory</div><div className="v">{hardware.ram ? memGB(hardware.ram) : "—"}</div></div>
          <div className="fact"><div className="k">Graphics</div><div className="v">{hardware.unifiedMemory ? "Built-in (shared memory)" : g ? `${g.name} · ${memGB(g.vram)}` : "Uses the processor"}</div></div>
          <div className="fact"><div className="k">Free space</div><div className="v">{hardware.diskFree ? gb(hardware.diskFree) : "—"}</div></div>
        </GlowCard>
        {/* Tiles that fill each row from left to right. */}
        <div className="tile-grid">
          {ready.map((m) => {
            const p = downloads[m.model.id];
            const downloading = m.downloading || p?.state === "downloading";
            const isDefault = m.model.id === defaultId;
            const repo = m.model.files?.find((f) => f.role === "model")?.repo;
            return (
              <GlowCard key={m.model.id} className="model-tile">
                <div className="tile-head">
                  <h3>{m.model.title}</h3>
                  <div className="sub">By {m.model.maker} · {gb(m.size)} · {m.fits ? m.speedLabel : "Too big for this computer"}</div>
                  <div className="pills">
                    {m.model.thinks && <Thinks />}
                    {m.model.vision && <SeesPictures />}
                    {m.note && !m.installed && <Caution text={m.note} />}
                    {repo && <HuggingFace repo={repo} />}
                    {(m.recommended || m.forCoding) && <span className="pill accent">{pickName(m)}</span>}
                    {m.model.terms && <Tip tip={m.model.terms}><span className="pill" aria-label={`License terms: ${m.model.terms}`}>License terms</span></Tip>}
                    {m.installed && <span className="pill green">Installed</span>}
                    {isDefault && m.installed && <span className="pill">Default</span>}
                  </div>
                  {p?.state === "error" && <div className="note"><IWarn size={14} /> {p.error}</div>}
                </div>
                <div className="tile-foot">
                  <Power tier={m.model.tier} />
                  {m.installed && m.strata && downloading ? (
                    <div>
                      <DownloadBar p={p} />
                      <button className="btn ghost small" style={{ marginTop: 6 }} onClick={() => onCancel(m.model.id)}>Cancel</button>
                    </div>
                  ) : m.installed ? (
                    <>
                      {faster(m)}
                      <button className="btn small" onClick={() => onLoad(m.model.id)}>Load with settings…</button>
                      <div className="tile-pair">
                        {!isDefault && <button className="btn small" onClick={() => onDefault(m.model.id)}><ICheck size={14} /> Use by default</button>}
                        <button className="btn small ghost" onClick={() => setConfirm(m)}><ITrash size={14} /> Remove</button>
                      </div>
                    </>
                  ) : downloading ? (
                    <div>
                      <DownloadBar p={p} />
                      <button className="btn ghost small" style={{ marginTop: 6 }} onClick={() => onCancel(m.model.id)}>Cancel</button>
                    </div>
                  ) : (
                    <>
                      {m.strata && <div className="tile-offer">{withStrata(m.strata)}</div>}
                      <button className={`btn small ${m.recommended || m.forCoding ? "primary" : ""}`} disabled={!m.enoughDisk} onClick={() => onDownload(m.model.id)}>
                        <IDownload size={14} /> Download
                      </button>
                    </>
                  )}
                </div>
              </GlowCard>
            );
          })}
        </div>

        <div className="section" style={{ marginTop: 30 }}>
          <span className="label">Your own model files</span>
          <div className="tile-grid">
            {own.map((m) => {
              const isDefault = m.model.id === defaultId;
              // A file of a built-in model can borrow that model's picture
              // reader and MTP file.
              const reader = m.installed ? m.model.pictureReader : undefined;
              const speedUp = m.installed ? m.model.speedUp : undefined;
              const p = downloads[m.model.id];
              const fetching = m.downloading || p?.state === "downloading";
              const offers = reader || speedUp || m.installed && m.strata;
              return (
                <GlowCard key={m.model.id} className="model-tile">
                  <div className="tile-head">
                    <h3 className="file-name" title={m.model.path}>{m.model.title}</h3>
                    <div className="sub">{m.installed ? `${gb(m.size)} · ${m.fits ? m.speedLabel : "May be too big for this computer"}` : "File not found"}</div>
                    <div className="pills">
                      {m.installed && m.model.thinks && <Thinks />}
                      {m.installed && m.model.vision && <SeesPictures />}
                      {!m.installed && <Caution text="Can't find this file any more — it may have been moved or deleted." />}
                      {m.installed && m.note && <Caution text={m.note} />}
                      {isDefault && m.installed && <span className="pill">Default</span>}
                    </div>
                    {offers && p?.state === "error" && <div className="note"><IWarn size={14} /> {p.error}</div>}
                  </div>
                  <div className="tile-foot">
                    {offers && (fetching ? (
                      <div>
                        <DownloadBar p={p} />
                        <button className="btn ghost small" style={{ marginTop: 6 }} onClick={() => onCancel(m.model.id)}>Cancel</button>
                      </div>
                    ) : (
                      <>
                        {(reader || speedUp) && <div className="tile-offer">Files made for {(reader ?? speedUp)!.from}:</div>}
                        {reader && <button className="btn small primary" onClick={() => onHelper(m.model.id, "vision")}><IDownload size={14} /> Let it see pictures · {size(reader.file.size)}</button>}
                        {speedUp && <button className="btn small primary" title="Multi-token prediction: lets the model write several words at a time, so replies come faster" onClick={() => onHelper(m.model.id, "draft")}><IDownload size={14} /> MTP file · {size(speedUp.file.size)}</button>}
                        {faster(m)}
                      </>
                    ))}
                    {m.installed && <button className="btn small" onClick={() => onLoad(m.model.id)}>Load with settings…</button>}
                    <div className="tile-pair">
                      {m.installed && !isDefault && <button className="btn small" onClick={() => onDefault(m.model.id)}><ICheck size={14} /> Use by default</button>}
                      <button className="btn small ghost" onClick={() => setConfirm(m)}><ITrash size={14} /> Remove</button>
                    </div>
                  </div>
                </GlowCard>
              );
            })}
            <GlowCard className="model-tile">
              <div className="tile-head">
                <h3>Use a model file from your computer</h3>
                <div className="sub">Already have an AI model file? Choose it and run it — nothing is copied or uploaded.</div>
              </div>
              <div className="tile-foot">
                <button className="btn small" disabled={adding} onClick={addOwn}><IPlus size={14} /> {adding ? "Choosing…" : "Choose a file…"}</button>
              </div>
            </GlowCard>
          </div>
        </div>
      </div>
      {confirm && (confirm.model.custom ? (
        <Confirm title={`Stop using ${confirm.model.title}?`}
          body={<>OpenClose will take it off this list. Your file is not deleted — it stays where it is on your computer.</>}
          confirmLabel="Remove from list" onCancel={() => setConfirm(null)}
          onConfirm={() => { onDelete(confirm.model.id); setConfirm(null); }} />
      ) : (
        <Confirm title={`Remove ${confirm.model.title}?`}
          body={<>This frees {gb(confirm.size)} of disk space. Your chats are kept, and you can download the model again any time.</>}
          confirmLabel="Remove" onCancel={() => setConfirm(null)}
          onConfirm={() => { onDelete(confirm.model.id); setConfirm(null); }} />
      ))}
    </div>
  );
}

/* ------------------------------------------------------------------ Settings */

function PhoneSection({ settings, save, onError }: { settings: Settings; save: (v: Partial<Settings>) => void; onError: (message: string) => void }) {
  const [phone, setPhone] = useState<Awaited<ReturnType<typeof api.phoneStatus>>>();
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    let mounted = true;
    const refresh = () => api.phoneStatus().then((p) => { if (mounted) setPhone(p); });
    refresh();
    const timer = setInterval(refresh, 2000);
    return () => { mounted = false; clearInterval(timer); };
  }, []);
  const enabled = !!(phone?.online || phone?.peer);
  async function change() {
    setBusy(true);
    try {
      if (enabled) { await api.forgetPhone(); save({ phoneScreen: false, phoneControl: false, phoneCommands: false }); }
      else await api.pairPhone();
      setPhone(await api.phoneStatus());
    } catch (e) { onError(errText(e)); }
    finally { setBusy(false); }
  }
  return <div className="section">
    <span className="label">Android phone</span>
    <div className="card">
      <div className="setting">
        <div><div className="t">Private access over Tailscale</div>
          <div className="d">Connect both devices to the same Tailscale network. One paired phone can read chats and files, choose project folders, send prompts and approve changes while OpenClose is running. For the sources of a reply, the phone shows website icons, which this computer downloads from those websites.</div>
        </div>
        <button className="btn small" disabled={busy || !phone} onClick={change}>{enabled ? "Turn off and forget" : "Pair phone"}</button>
      </div>
      {enabled && <div className="setting" style={{ display: "block", userSelect: "text" }}>
        <div className="t">Computer · {phone?.address}</div>
        {phone?.peer && <div className="d">Paired phone · {phone.peer}</div>}
        {phone?.code && <>
          <div className="d">In the Android app, open Settings and enter the computer address above and this private code. It expires in ten minutes.</div>
          <p><code>{phone.code.match(/.{4}/g)?.join(" ")}</code></p>
        </>}
        {phone?.problem && <div className="d">{phone.problem}</div>}
      </div>}
      {enabled && <div className="setting">
        <div><div className="t">Show this screen on your phone</div>
          <div className="d">Lets the paired phone see everything on this computer's displays, live, from Screen at the bottom of the app. A note at the top of this window shows while it is looking. Works on Windows for now.</div></div>
        <Toggle on={!!settings.phoneScreen} onChange={(v) => save({ phoneScreen: v, phoneControl: false })} label="Show this screen on your phone" />
      </div>}
      {enabled && settings.phoneScreen && <div className="setting">
        <div><div className="t">Control this computer from your phone</div>
          <div className="d">Lets the paired phone use the mouse and keyboard in every program here, as if someone were sitting at this computer. Anyone holding the phone while it is unlocked can do the same, so keep a screen lock on it.</div></div>
        <Toggle on={!!settings.phoneControl} onChange={(v) => save({ phoneControl: v })} label="Control this computer from your phone" />
      </div>}
      {enabled && <div className="setting">
        <div><div className="t">Open project pages on your phone</div>
          <div className="d">Adds a globe to coding chats on the paired phone. It opens a page of the project, and the phone runs it itself: from a web app running on this computer, or straight from the project's files. The phone can open any web app OpenClose finds running here. Pages can load things from the internet, over your phone's connection.</div></div>
        <Toggle on={!settings.noPhonePages} onChange={(v) => save({ noPhonePages: !v })} label="Open project pages on your phone" />
      </div>}
      {enabled && <div className="setting">
        <div><div className="t">Run commands from your phone</div>
          <div className="d">Gives the commands in coding replies a Run button on the paired phone. They run in the project folder on this computer with your own access, as if you had clicked Run here, and Undo doesn't cover what they do. The phone can only run commands that a reply shows, and it asks you each time. Anyone holding the phone while it is unlocked can do the same.</div></div>
        <Toggle on={!!settings.phoneCommands} onChange={(v) => save({ phoneCommands: v })} label="Run commands from your phone" />
      </div>}
      {enabled && <StorageSetting onError={onError} />}
    </div>
  </div>;
}

/** The folder that Drive on the phone keeps its files in. */
const room = (bytes: number) => bytes >= 9.995e11 ? (bytes / 1e12).toFixed(1) + " TB" : gb(bytes);

function StorageSetting({ onError }: { onError: (message: string) => void }) {
  const [drive, setDrive] = useState<Awaited<ReturnType<typeof api.driveStatus>>>();
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    let mounted = true;
    // The phone can choose the folder too, so this keeps up with it.
    const refresh = () => api.driveStatus().then((d) => { if (mounted) setDrive(d); });
    refresh();
    const timer = setInterval(refresh, 4000);
    return () => { mounted = false; clearInterval(timer); };
  }, []);
  async function change(act: () => ReturnType<typeof api.driveStatus>) {
    setBusy(true);
    try { setDrive(await act()); } catch (e) { onError(errText(e)); }
    finally { setBusy(false); }
  }
  return <div className="setting">
    <div style={{ minWidth: 0 }}><div className="t">Storage</div>
      <div className="d">The folder Drive uses at the bottom of the phone app. The paired phone can open, add, edit and delete files in it from anywhere, and nothing goes through a cloud service. Deleted files wait in Drive's trash, in a hidden folder inside this one.</div>
      {drive?.folder && <div className="d" style={{ userSelect: "text", overflowWrap: "anywhere" }}><b>{drive.folder}</b>{" · "}
        {drive.missing ? "This folder can't be opened. Connect the disk it is on, or choose another folder." : drive.total ? `${room(drive.free)} free of ${room(drive.total)}` : ""}</div>}
    </div>
    <div style={{ display: "flex", gap: 8, flexShrink: 0 }}>
      {drive?.folder && <button className="btn small ghost" disabled={busy} title="Your files stay where they are" onClick={() => change(api.forgetDriveFolder)}>Stop using</button>}
      {drive?.folder && !drive.missing && <button className="btn small" onClick={() => api.openDriveFolder().catch((e) => onError(errText(e)))}>Open</button>}
      <button className="btn small" disabled={busy || !drive} onClick={() => change(api.chooseDriveFolder)}>{drive?.folder ? "Change…" : "Choose folder…"}</button>
    </div>
  </div>;
}

export function SettingsPage({
  settings, version, platform, update, downloads, onSave, onError,
}: { settings: Settings; version: string; platform: string; update: UpdateInfo; downloads: Record<string, DownloadProgress>; onSave: (s: Settings) => void; onError: (m: string) => void }) {
  const [s, setS] = useState(settings);
  const [advanced, setAdvanced] = useState(!!settings.searchUrl);
  useEffect(() => setS(settings), [settings]);
  const save = (patch: Partial<Settings>) => {
    const next = { ...s, ...patch };
    setS(next);
    onSave(next);
  };
  return (
    <div className="scroll">
      <div className="page fade-in" style={{ maxWidth: 820 }}>
        <div className="page-head"><div><h1>Settings</h1></div></div>

        <div className="section">
          <span className="label">About you</span>
          <div className="card">
            <div className="setting" style={{ display: "block" }}>
              <div className="t">Your name</div>
              <div className="d" style={{ marginBottom: 10 }}>So AI can address you personally.</div>
              <input className="field" value={s.name} placeholder="e.g. Jordan" onChange={(e) => setS({ ...s, name: e.target.value })} onBlur={() => onSave(s)} />
            </div>
            <div className="setting" style={{ display: "block" }}>
              <div className="t">What should your AI know about you?</div>
              <div className="d" style={{ marginBottom: 10 }}>Your job, how you like answers, things to keep in mind. For example: “I'm new to this, so keep answers simple and explain any technical words.”</div>
              <textarea className="field" value={s.aboutMe} onChange={(e) => setS({ ...s, aboutMe: e.target.value })} onBlur={() => onSave(s)} />
            </div>
          </div>
        </div>

        <div className="section">
          <span className="label">Look</span>
          <div className="card">
            <div className="setting">
              <div><div className="t">Light mode</div><div className="d">Dark text on a light background, in every OpenClose window. The sun or moon in the title bar switches it too. The phone app has its own switch.</div></div>
              <Toggle on={s.theme === "light"} onChange={(v) => save({ theme: v ? "light" : "" })} label="Light mode" />
            </div>
          </div>
        </div>

        <MemorySection settings={s} save={save} onError={onError} />

        <div className="section">
          <span className="label">Coding</span>
          <div className="card">
            <div className="setting">
              <div><div className="t">Let tested pages load code libraries</div><div className="d">When the AI tries a web project in its browser, pages can load code libraries from cdnjs, jsDelivr and unpkg, as they do for you. Those sites see which libraries are asked for. Nothing else on the internet can be reached.</div></div>
              <Toggle on={!s.noWebLibraries} onChange={(v) => save({ noWebLibraries: !v })} label="Let tested pages load code libraries" />
            </div>
            <div className="setting">
              <div><div className="t">Let commands download packages and tools</div><div className="d">When the AI builds a project, its commands can download what the project needs from official package sites such as npm, PyPI, Go, NuGet, Maven Central, Google's Android site, Gradle, GitHub, GitLab and SourceForge. That includes code libraries and tools like JUCE, CMake, pluginval and installer makers. Those sites see what is downloaded. Nothing else on the internet can be reached.</div></div>
              <Toggle on={!s.noPackageDownloads} onChange={(v) => save({ noPackageDownloads: !v })} label="Let commands download packages and tools" />
            </div>
            <div className="setting">
              <div><div className="t">Let the AI search the web</div><div className="d">While it codes, the AI can look up how a library works or what an error means. It writes the search words itself and is told to keep your code and passwords out of them. Search engines see those words, and OpenClose downloads the best pages for the AI to read. You see each search in the reply. Web search in the message box is the same switch.</div></div>
              <Toggle on={!s.noCodingSearch} onChange={(v) => save({ noCodingSearch: !v })} label="Let the AI search the web" />
            </div>
            <StepLimit steps={s.codingSteps || 0} save={(codingSteps) => save({ codingSteps })} />
            <div className="setting">
              <div><div className="t">Audio plugin testing</div><div className="d">For people making audio plugins, the effects and instruments music programs use. The AI can load the plugins it builds in REAPER, out of sight, play test sounds through them, listen to what comes out and try their windows. You need REAPER installed, and its own license terms apply. Works on Windows for now. Leave it off otherwise, so the AI isn't given tools it won't use.</div></div>
              <Toggle on={!!s.pluginTesting} onChange={(v) => save({ pluginTesting: v })} label="Audio plugin testing" />
            </div>
            <AndroidSetting settings={s} save={save} progress={downloads["android-tools"]} onError={onError} />
            <div className="setting" style={{ display: "block" }}>
              <div className="t">Test environment</div>
              <div className="d" style={{ marginBottom: 10 }}>Optional. The AI runs tests in a temporary copy of the project on this computer. To run them in a trusted Linux image already installed in local Docker instead, enter its name. No images are downloaded.</div>
              <input className="field" placeholder="e.g. node:22" value={s.sandboxImage ?? ""} onChange={(e) => setS({ ...s, sandboxImage: e.target.value.trim() })} onBlur={() => onSave(s)} />
            </div>
          </div>
        </div>

        <AgentSection settings={s} save={save} onError={onError} />
        <AppsSection settings={s} save={save} />
        <ServicesSection settings={s} save={save} onError={onError} />

        <div className="section">
          <span className="label">Answers</span>
          <div className="card">
            <div className="setting">
              <div><div className="t">Show the AI's thinking</div><div className="d">Some models think before they answer. Show that thinking in a small box above the reply.</div></div>
              <Toggle on={s.showThinking} onChange={(v) => save({ showThinking: v })} label="Show thinking" />
            </div>
            <div className="setting" style={{ display: "block" }}>
              <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 20 }}>
                <div><div className="t">Turn off the system prompt</div><div className="d">Send normal questions with no built-in instructions. Coding and spreadsheet modes still use instructions.</div></div>
                <Toggle on={s.systemPromptOff} onChange={(v) => save({ systemPromptOff: v })} label="Turn off the system prompt" />
              </div>
              {s.systemPromptOff && (
                <div className="notice" style={{ alignItems: "flex-start", marginTop: 12 }}>
                  <IWarn size={15} style={{ flex: "none", marginTop: 1 }} />
                  <span><b>Experimental.</b> With the system prompt off, the AI doesn't know today's date, your name, what you've told it about yourself or your saved memories, and it isn't asked to use plain words or to say when it's unsure.</span>
                </div>
              )}
            </div>
          </div>
        </div>

        <div className="section">
          <span className="label">Web search</span>
          <div className="card">
            <div className="setting">
              <div><div className="t">Search the web by default</div><div className="d">When on, new questions in chats are looked up on the web and every source is cited, and the AI can show pictures it finds online. Searches go through a search service built into OpenClose — no account or key needed.</div></div>
              <Toggle on={s.webSearch} onChange={(v) => save({ webSearch: v })} label="Search the web by default" />
            </div>
            {advanced ? (
              <div className="setting" style={{ display: "block" }}>
                <div className="t">Use my own SearXNG server (optional)</div>
                <div className="d" style={{ marginBottom: 10 }}>Leave empty to use the built-in one.</div>
                <input className="field" value={s.searchUrl ?? ""} placeholder="http://localhost:8080" onChange={(e) => setS({ ...s, searchUrl: e.target.value })} onBlur={() => onSave(s)} />
              </div>
            ) : (
              <div className="setting"><button className="btn ghost small" onClick={() => setAdvanced(true)}>Advanced…</button></div>
            )}
          </div>
        </div>

        <PhoneSection settings={s} save={save} onError={onError} />
        <DocsSection />

        <div className="section">
          <span className="label">Storage</span>
          <div className="card">
            <div className="setting">
              <div><div className="t">Your data folder</div><div className="d">Chats, files and AI models are stored here.</div></div>
              <button className="btn small" onClick={() => api.openDataFolder().catch((e) => onError(errText(e)))}><IFolder size={14} /> Open folder</button>
            </div>
          </div>
        </div>

        <div className="section">
          <span className="label">About</span>
          <div className="card">
            <div className="setting">
              <div><div className="t">OpenClose {version}</div><div className="d">Made by Jonathan Jasperse. Powered by llama.cpp and SearXNG.</div></div>
              <button className="btn small" onClick={() => api.openURL("https://github.com/jonathanjasperse/OpenClose")}><IExternal size={14} /> OpenClose on GitHub</button>
            </div>
            <UpdateSetting settings={s} save={save} update={update} progress={downloads["update"]} platform={platform} onError={onError} />
          </div>
        </div>
      </div>
    </div>
  );
}

/** Permanently deletes chats, files, scheduled messages and logs. Models stay. */
export function DataPage({ onDeleted, onError }: { onDeleted: () => void; onError: (m: string) => void }) {
  const [usage, setUsage] = useState<DataUsage | null>(null);
  const [confirm, setConfirm] = useState(false);
  const [busy, setBusy] = useState(false);
  const load = () => api.dataUsage().then(setUsage).catch(() => {});
  useEffect(() => { load(); }, []);

  const run = async () => {
    setConfirm(false);
    setBusy(true);
    try {
      await api.deleteAllData();
      onDeleted();
    } catch (e) {
      onError(errText(e));
    } finally {
      setBusy(false);
      load();
    }
  };

  const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;
  const empty = usage !== null && usage.chats === 0 && usage.files === 0 && usage.bytes === 0;
  return (
    <div className="scroll">
      <div className="page fade-in" style={{ maxWidth: 820 }}>
        <div className="page-head">
          <div>
            <h1>Delete data</h1>
            <p>Wipe everything the application has saved from your use of it. This happens on this computer and can't be undone.</p>
          </div>
        </div>

        <div className="section">
          <span className="label">What will be deleted</span>
          <div className="card">
            <div className="setting"><div><div className="t">Your chats</div><div className="d">Every conversation, including pinned ones.</div></div></div>
            <div className="setting"><div><div className="t">Your files</div><div className="d">Your Library, the list of project folders and their undo history, and the copies made when the AI tests a project. The project folders and the files in them stay as they are.</div></div></div>
            <div className="setting"><div><div className="t">Scheduled messages</div><div className="d">All of them, including ones that haven't run yet.</div></div></div>
            <div className="setting"><div><div className="t">Logs and saved details</div><div className="d">Activity logs, saved memories, skills, your name and notes in Settings.</div></div></div>
          </div>
        </div>

        <div className="section">
          <span className="label">What stays</span>
          <div className="card">
            <div className="setting"><div><div className="t">Your AI models</div><div className="d">Models you downloaded or added stay installed, so you can start chatting again right away.</div></div></div>
          </div>
        </div>

        <div className="section">
          <div className="card">
            <div className="setting">
              <div>
                <div className="t">{usage === null ? "Checking…" : empty ? "There's nothing to delete" : `${plural(usage.chats, "chat", "chats")} and ${plural(usage.files, "file", "files")}`}</div>
                <div className="d">{usage !== null && !empty ? `About ${size(usage.bytes)} will be freed.` : "Your data will show up here as you use the app."}</div>
              </div>
              <button className="btn small danger-solid" disabled={busy || empty} onClick={() => setConfirm(true)}>
                <ITrash size={14} /> {busy ? "Deleting…" : "Delete my data"}
              </button>
            </div>
          </div>
        </div>
      </div>
      {confirm && (
        <Confirm
          title="Delete all of your data?"
          body={<>Your chats, files, scheduled messages and logs will be permanently removed from this computer. Your AI models will stay. This can't be undone.</>}
          confirmLabel="Delete everything"
          onCancel={() => setConfirm(false)}
          onConfirm={run}
        />
      )}
    </div>
  );
}

// The same number as maxCodingSteps in internal/chat/strays.go.
const standardSteps = 500;

/** How many steps a coding reply may take. 0 is the standard limit, -1 none. */
function StepLimit({ steps, save }: { steps: number; save: (steps: number) => void }) {
  const limited = steps >= 0, now = steps > 0 ? steps : standardSteps;
  const [text, setText] = useState(String(now));
  useEffect(() => setText(String(now)), [now]);
  const keep = () => {
    const typed = Math.round(Number(text.replace(/[,\s]/g, "")));
    if (!text.trim() || !Number.isFinite(typed)) { setText(String(now)); return; }
    const n = Math.min(10000, Math.max(10, typed));
    setText(String(n));
    if (n !== now) save(n === standardSteps ? 0 : n);
  };
  return <div className="setting">
    <div><div className="t">Step limit for coding replies</div><div className="d">{limited
      ? "A reply that reaches this many steps stops and tells you what is left. Each file it reads, change it makes or command it runs is a step. You can set 10 to 10,000."
      : "There is no limit. A reply goes on until the AI is done, and you can stop it at any time. At an online service, a long reply can cost a lot."} It always stops if it goes round in circles. A change counts from your next message.</div></div>
    <div className="step-limit">
      {limited && <input className="field" inputMode="numeric" aria-label="Most steps in a coding reply" value={text}
        onChange={(e) => setText(e.target.value)} onBlur={keep} onKeyDown={(e) => { if (e.key === "Enter") e.currentTarget.blur(); }} />}
      <Toggle on={limited} onChange={(v) => save(v ? 0 : -1)} label="Step limit for coding replies" />
    </div>
  </div>;
}
