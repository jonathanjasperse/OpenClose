import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type {
  Bootstrap, Chat, ChatEvent, ChatFolder, ChatSummary, DownloadProgress, EngineState, HistoryEntry, LibFile, Live, ModelInfo,
  Mode, Project, QueuedMessage, ScheduledTask, Settings,
} from "./lib/types";
import { api, errText, offFileDrop, on, onFileDrop } from "./lib/api";
import { chatDefaults, defaultMode } from "./lib/mode";
import { playAsk, playDone } from "./lib/sound";
import { RunContext, type RunCommands, type Runner } from "./lib/run";
import { latestTasks } from "./lib/tasks";
import { LoadOptions } from "./components/LoadOptions";
import { SidePanel, type PanelRequest } from "./components/SidePanel";
import { TitleBar } from "./components/TitleBar";
import { Sidebar, type View } from "./components/Sidebar";
import { Composer } from "./components/Composer";
import { ChatView } from "./components/ChatView";
import { ArtTitle, Home, type Suggestion } from "./components/Home";
import { UndoProvider } from "./components/History";
import { Welcome } from "./components/Welcome";
import { DataPage, LibraryPage, ModelsPage, SettingsPage } from "./components/Pages";
import { IFolder } from "./components/Icons";
import { Lightbox, Menu, Toasts, type Toast } from "./components/Popover";
import { Markup } from "./components/Markup";
import { ScheduleEditor, SchedulePage, friendlyTime, type EditorInit } from "./components/Schedule";

interface SendOpts {
  mode: Mode;
  chatId: string | null;
  text: string;
  attachments: LibFile[];
  web: boolean;
  sheet: boolean;
  regenerate?: boolean;
  /** The chat folder a brand-new chat goes in. */
  folder?: string;
}

export default function App() {
  const [mode, setMode] = useState<Mode>(chatDefaults);
  const [loadId, setLoadId] = useState("");
  const [projects, setProjects] = useState<Project[]>([]);
  // Coding replies' changes to project folders, newest first, for undo.
  const [history, setHistory] = useState<HistoryEntry[]>([]);
  const [boot, setBoot] = useState<Bootstrap | null>(null);
  const [settings, setSettings] = useState<Settings | null>(null);
  const [models, setModels] = useState<ModelInfo[]>([]);
  const [recommendation, setRecommendation] = useState<ModelInfo[]>([]);
  const [chats, setChats] = useState<ChatSummary[]>([]);
  const [folders, setFolders] = useState<ChatFolder[]>([]);
  const [engine, setEngine] = useState<EngineState>({ status: "stopped", modelId: "", nCtx: 0, vision: false });
  const [view, setView] = useState<View>("chat");
  const [chatId, setChatId] = useState<string | null>(null);
  const [chat, setChat] = useState<Chat | null>(null);
  const [live, setLive] = useState<Record<string, Live>>({});
  const [usage, setUsage] = useState<Record<string, { used: number; max: number }>>({});
  const [pending, setPending] = useState<LibFile[]>([]);
  const [draft, setDraft] = useState("");
  const [web, setWeb] = useState(false);
  const [sheet, setSheet] = useState(false);
  const [modelId, setModelId] = useState("");
  const [downloads, setDownloads] = useState<Record<string, DownloadProgress>>({});
  const [toasts, setToasts] = useState<Toast[]>([]);
  const [prefill, setPrefill] = useState<{ text: string; n: number } | undefined>();
  const [collapsed, setCollapsed] = useState(false);
  // The browser and terminal panel in coding mode. Once opened it stays
  // loaded, so hiding it or switching modes stops nothing that runs in it.
  const [panel, setPanel] = useState(false);
  const [panelUsed, setPanelUsed] = useState(false);
  const [panelRequest, setPanelRequest] = useState<PanelRequest | null>(null);
  // A command the user clicked Run on in a chat with several projects, while
  // a menu at that button asks where to run it.
  const [runWhere, setRunWhere] = useState<{ commands: string[]; at: HTMLElement } | null>(null);
  const [watched, setWatched] = useState(false); // by the paired phone
  const [dragging, setDragging] = useState(false);
  const [adding, setAdding] = useState(0); // files being read after a drop
  const [lightbox, setLightbox] = useState<string | null>(null);
  const [markup, setMarkup] = useState<{ src: string; caption?: string; chatId: string } | null>(null);
  const [query, setQuery] = useState("");

  const chatIdRef = useRef<string | null>(null);
  chatIdRef.current = chatId;
  const finished = useRef(new Set<string>());
  // Messages written while the AI was answering, per chat.
  const [queue, setQueue] = useState<Record<string, QueuedMessage[]>>({});
  const queueRef = useRef(queue);
  queueRef.current = queue;
  const flushRef = useRef<(chatId: string) => void>(() => {});
  const stopped = useRef(new Set<string>()); // chats whose reply the user stopped
  const [schedules, setSchedules] = useState<ScheduledTask[]>([]);
  const [editor, setEditor] = useState<EditorInit | null>(null);
  // The folder whose + started the new chat on screen. The chat is filed
  // there once its first message makes it.
  const [newIn, setNewIn] = useState<string | null>(null);
  // Folders belong to one mode, so switching modes forgets it.
  useEffect(() => setNewIn(null), [mode.coding]);

  const toast = useCallback((text: string, kind: Toast["kind"] = "error") => {
    const id = Date.now() + Math.random();
    setToasts((t) => [...t, { id, text, kind }]);
    // Errors stay up longer so they can't be missed (click to dismiss).
    setTimeout(() => setToasts((t) => t.filter((x) => x.id !== id)), kind === "error" ? 15000 : 6500);
  }, []);

  // The Run button on a command in a coding reply, and Watch on one the AI
  // is running: both show it in the side panel.
  const chatProjects = useMemo(() => projects.filter((p) => mode.folders.includes(p.id)), [projects, mode.folders]);
  const askPanel = useCallback((request: { commands: string[]; project: Project; chat: string } | { watch: true }) => {
    setRunWhere(null);
    setPanelUsed(true);
    setPanel(true);
    setPanelRequest({ ...request, n: Date.now() });
  }, []);
  const runCommands = useCallback<RunCommands>((commands, at) => {
    if (chatProjects.length > 1) setRunWhere({ commands, at });
    else if (chatProjects.length) askPanel({ commands, project: chatProjects[0], chat: chatId ?? "" });
    else toast("Choose this chat's project folder first, so the command runs in the right place.");
  }, [chatProjects, chatId, askPanel, toast]);
  // Which of this chat's commands the user ran before, and when.
  const [ran, setRan] = useState<{ chat: string; when: Record<string, number> }>({ chat: "", when: {} });
  const refreshRan = useCallback((chat: string) => {
    api.ranCommands(chat).then((when) => { if (chat === chatIdRef.current) setRan({ chat, when: when ?? {} }); }).catch(() => {});
  }, []);
  useEffect(() => { if (chatId && mode.coding) refreshRan(chatId); }, [chatId, mode.coding, refreshRan]);
  const runner = useMemo<Runner>(() => ({ run: runCommands, ran: ran.chat === chatId ? ran.when : {} }), [runCommands, ran, chatId]);

  const refreshHistory = useCallback(() => {
    api.changeHistory().then((h) => setHistory(h ?? [])).catch(() => {});
  }, []);
  const refreshChats = useCallback((q = query) => api.listChats(q).then((l) => setChats(l ?? [])), [query]);
  const refreshFolders = useCallback(() => api.chatFolders().then((l) => setFolders(l ?? [])).catch(() => {}), []);
  const refreshModels = useCallback(async () => {
    const [all, rec] = await Promise.all([api.listModels(), api.recommendation()]);
    setModels(all ?? []);
    setRecommendation(rec ?? []);
  }, []);

  // ---- startup
  useEffect(() => {
    api.bootstrap().then((b) => {
      setBoot(b);
      api.projects().then((list) => setProjects(list ?? [])).catch((e) => toast(errText(e)));
      refreshHistory();
      setSettings(b.settings);
      setModels(b.models ?? []);
      setRecommendation(b.recommendation ?? []);
      setChats(b.chats ?? []);
      refreshFolders();
      setEngine(b.engine);
      setWeb(b.settings.webSearch);
      setModelId(b.settings.defaultModel);
      api.listSchedules().then((l) => setSchedules(l ?? [])).catch(() => {});
      // Warm up the default model so the first answer comes quickly.
      if ((b.models ?? []).some((m) => m.installed)) api.prepareModel(b.settings.defaultModel);
    }).catch((e) => toast(errText(e)));
  }, [toast, refreshHistory]);

  // ---- events from Go
  useEffect(() => {
    const offs = [
      on<string>("phone-change", (id) => {
        api.projects().then((list) => setProjects(list ?? []));
        api.listChats("").then((l) => setChats(l ?? []));
        if (id && chatIdRef.current === id) api.getChat(id).then((c) => {
          if (chatIdRef.current === c.id) setChat(c);
        });
        refreshHistory();
      }),
      on<ChatEvent>("chat", (e) => {
        if (e.type === "title") {
          setChats((cs) => cs.map((c) => (c.id === e.chatId ? { ...c, title: e.title ?? c.title } : c)));
          setChat((c) => (c && c.id === e.chatId ? { ...c, title: e.title ?? c.title } : c));
          return;
        }
        if (e.type === "usage") {
          setUsage((u) => ({ ...u, [e.chatId]: { used: e.used ?? 0, max: e.max ?? 0 } }));
          return;
        }
        if (e.type === "done") {
          finished.current.add(e.messageId);
          setLive((l) => { const n = { ...l }; delete n[e.chatId]; return n; });
          // Chime as the chat's light goes out, but not when the user pressed
          // Stop, nor when a waiting message will start the next reply at once.
          if (!stopped.current.delete(e.chatId) && !queueRef.current[e.chatId]?.length) playDone();
          if (e.max) setUsage((u) => ({ ...u, [e.chatId]: { used: e.used ?? 0, max: e.max ?? 0 } }));
          if (chatIdRef.current === e.chatId) {
            // Put the saved reply in place of the live one in the same update.
            // Waiting for getChat left the page without the reply for a
            // moment, so it shrank and the scroll position jumped.
            const saved = e.message;
            if (saved) {
              setChat((c) => (c && c.id === e.chatId && !c.messages.some((m) => m.id === saved.id)
                ? { ...c, messages: [...c.messages, saved] } : c));
            }
            api.getChat(e.chatId).then((c) => { if (chatIdRef.current === c.id) setChat(c); }).catch(() => {});
          }
          api.listChats("").then((l) => setChats(l ?? []));
          if (e.message?.actions?.some((a) => a.change || a.changes)) refreshHistory();
          // Send the next waiting message for this chat, if any.
          setTimeout(() => flushRef.current(e.chatId), 30);
          return;
        }
        if (e.type === "error") return; // shown inside the reply
        if (e.type === "approval") playAsk();
        setLive((l) => {
          const cur: Live = l[e.chatId] ?? { chatId: e.chatId, assistantId: e.messageId, status: "", thinking: "", content: "", sources: [], started: Date.now() };
          const n = { ...cur };
          switch (e.type) {
            case "approval": n.approval = e; n.status = "Waiting for your review"; break;
            // The user answered: take the card away now, not when the action ends.
            case "resolved": n.approval = undefined; n.status = e.text ?? ""; break;
            case "action": n.approval = undefined; n.status = ""; n.command = undefined; if (e.action) n.actions = [...(n.actions ?? []), e.action]; break;
            case "progress": n.progress = e.used; n.status = e.text ?? ""; break;
            case "status": n.status = e.text ?? ""; n.command = e.command; break;
            case "sources": n.sources = e.sources ?? []; break;
            case "compacted": n.compacted = e.text; break;
            case "thinking":
              n.thinking += e.text ?? "";
              if (!n.thinkStart) n.thinkStart = Date.now();
              break;
            case "content":
              n.content += e.text ?? "";
              if (n.thinkStart && !n.thinkEnd) n.thinkEnd = Date.now();
              n.status = "";
              break;
          }
          return { ...l, [e.chatId]: n };
        });
      }),
      on<EngineState>("engine", (next) => {
        setEngine(next);
        // A known cause is explained by the engine itself; otherwise suggest the usual fixes.
        if (next.status === "error") toast(next.hint || "The model couldn't start. If you changed its Advanced model settings, choose Reset to Auto there. Otherwise, try another model on the AI models page.");
      }),
      on<string>("notice", (m) => toast(m)),
      on<boolean>("phone-screen", setWatched),
      on<string[]>("memory", (saved) => toast(`Remembered for next time: ${saved.join(" ")} You can change this under Memory in Settings.`, "info")),
      on<ScheduledTask[]>("schedules", (l) => setSchedules(l ?? [])),
      on<{ title: string; chatId: string; error?: string }>("schedule-run", (r) => {
        if (r.error) toast(`Scheduled message "${r.title}" couldn't be sent: ${r.error}`);
        else toast(`Sent your scheduled message: "${r.title}"`, "info");
        api.listChats("").then((l) => setChats(l ?? []));
        if (r.chatId && r.chatId === chatIdRef.current) api.getChat(r.chatId).then(setChat).catch(() => {});
      }),
      on<DownloadProgress>("download", (p) => {
        setDownloads((d) => ({ ...d, [p.id]: p }));
        if (p.state === "error") toast(p.error || "The download stopped.");
      }),
      on<ModelInfo[]>("models", () => { refreshModels(); api.getSettings().then((s) => { setSettings(s); setModelId(s.defaultModel); }); }),
    ];
    return () => offs.forEach((off) => off());
  }, [refreshModels, refreshHistory, toast]);

  // ---- drag & drop files anywhere
  useEffect(() => {
    onFileDrop(async (paths) => {
      setDragging(false);
      setAdding((n) => n + 1);
      try {
        const files = await api.importFiles(paths);
        if (files?.length) setPending((p) => [...p, ...files]);
      } catch (e) { toast(errText(e)); }
      finally { setAdding((n) => n - 1); }
    });
    let depth = 0;
    const enter = (e: DragEvent) => { if (e.dataTransfer?.types.includes("Files")) { depth++; setDragging(true); } };
    const leave = () => { depth = Math.max(0, depth - 1); if (!depth) setDragging(false); };
    const drop = () => { depth = 0; setDragging(false); };
    window.addEventListener("dragenter", enter);
    window.addEventListener("dragleave", leave);
    window.addEventListener("drop", drop);
    return () => {
      offFileDrop();
      window.removeEventListener("dragenter", enter);
      window.removeEventListener("dragleave", leave);
      window.removeEventListener("drop", drop);
    };
  }, [toast]);

  // ---- keyboard shortcuts
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "n") { e.preventDefault(); newChat(); }
      // Find works in an open chat (ChatView). Elsewhere, keep the webview's
      // own find bar from appearing. On a Mac, Ctrl+F stays a text shortcut.
      const mac = /Mac|iPhone|iPad/.test(navigator.platform);
      if ((mac ? e.metaKey : e.ctrlKey) && e.key.toLowerCase() === "f") e.preventDefault();
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  });

  const installed = useMemo(() => models.filter((m) => m.installed), [models]);
  // The model the message box shows, the chosen one or else the first
  // installed, and whether it can see pictures: as loaded, or else as its
  // files say.
  const shownModel = installed.find((m) => m.model.id === modelId) ?? installed[0];
  const seesPictures = !shownModel || (engine.modelId === shownModel.model.id && engine.status === "ready" ? engine.vision : shownModel.model.vision);

  const openChat = async (id: string) => {
    setView("chat");
    setNewIn(null);
    try {
      const c = await api.getChat(id);
      setChatId(id);
      setMode(defaultMode(!!c.coding, c.folders ?? []));
      setChat(c);
      setSheet(!!c.sheetMode);
    } catch (e) { toast(errText(e)); }
  };

  function newChat() {
    setView("chat");
    setChatId(null);
    setChat(null);
    setMode(defaultMode(mode.coding));
    setSheet(false);
    setPending([]);
    setNewIn(null);
  }

  const sendTo = async (o: SendOpts) => {
    const sent = Date.now();
    try {
      const res = await api.send({
        chatId: o.chatId ?? "", text: o.text, attachmentIds: o.attachments.map((f) => f.id), webSearch: o.web,
        sheetMode: o.sheet, modelId, regenerate: !!o.regenerate, ...o.mode,
      });
      // File it before the chat list is next loaded, so it never shows
      // among the unfiled chats first.
      if (res.isNew && o.folder) await api.moveChatToFolder(res.chatId, o.folder).catch((e) => toast(errText(e)));
      if (!finished.current.has(res.assistantId)) {
        // Count from the moment it was sent, even if the reply's first
        // event got here before this answer did.
        setLive((l) => {
          const cur = l[res.chatId];
          if (cur) return { ...l, [res.chatId]: { ...cur, started: Math.min(cur.started ?? sent, sent) } };
          return { ...l, [res.chatId]: { chatId: res.chatId, assistantId: res.assistantId, status: "", thinking: "", content: "", sources: [], started: sent } };
        });
      }
      const viewing = chatIdRef.current;
      if (res.chatId !== viewing) {
        // A brand-new chat started from the home screen: open it.
        if (res.isNew && viewing === o.chatId) {
          setChatId(res.chatId);
          const opened = await api.getChat(res.chatId);
          if (!chatIdRef.current || chatIdRef.current === res.chatId) setChat(opened);
        }
      } else if (o.regenerate) {
        setChat((c) => {
          if (!c) return c;
          const msgs = [...c.messages];
          while (msgs.length && msgs[msgs.length - 1].role === "assistant") msgs.pop();
          return { ...c, messages: msgs };
        });
      } else {
        setChat((c) => (c && c.id === res.chatId ? { ...c, messages: [...c.messages, res.userMessage] } : c));
      }
      refreshChats("");
    } catch (e) {
      toast(errText(e));
    }
  };

  /** Send from the message box, or queue it while the AI is still answering.
   *  `only` sends just those files and leaves the box's own attachments be. */
  const send = (text: string, only?: LibFile[]) => {
    const attachments = only ?? pending;
    if (!only) setPending([]);
    if (chatId && live[chatId]) {
      const q: QueuedMessage = { id: `${Date.now()}-${Math.random()}`, text, attachments, web, sheet, mode };
      setQueue((qs) => ({ ...qs, [chatId]: [...(qs[chatId] ?? []), q] }));
      return;
    }
    sendTo({ chatId, text, attachments, web, sheet, mode, folder: chatId ? undefined : newIn ?? undefined });
  };

  /** Sends a picture the user drew on back to the chat it came from. */
  const sendMarkup = async (note: string, dataUrl: string) => {
    if (!markup || markup.chatId !== chatId) return;
    const stamp = new Date().toLocaleTimeString().replace(/[: ]/g, "-");
    try {
      const file = await api.importData(`Marked-up screenshot ${stamp}.png`, dataUrl);
      send(note || "Look at what I marked on this screenshot.", [file]);
      setMarkup(null);
    } catch (e) {
      toast(errText(e));
      throw e;
    }
  };

  flushRef.current = (cid: string) => {
    const waiting = queueRef.current[cid];
    // A follow-up accepted from the phone may already be running.
    if (!waiting?.length || live[cid]) return;
    const [next, ...rest] = waiting;
    setQueue((qs) => ({ ...qs, [cid]: rest }));
    sendTo({ chatId: cid, mode: next.mode, text: next.text, attachments: next.attachments, web: next.web, sheet: next.sheet });
  };

  const openScheduler = (prompt: string) => setEditor({
    prompt, chatId, chatTitle: chat?.title, web, sheet, modelId,
  });

  // A card starts a fresh idea: it replaces the text, the attachments and the
  // switches left over from whatever was picked before, so nothing carries
  // over from one card to the next.
  const pickSuggestion = (s: Suggestion) => {
    if (s.code) {
      setSheet(false);
      setMode(defaultMode(true));
      return;
    }
    if (!!s.web !== web) setWebSearch(!!s.web);
    setSheet(!!s.sheet);
    setPending([]);
    setDraft(s.text);
    setPrefill({ text: s.text, n: Date.now() });
  };

  const setWebSearch = (v: boolean) => {
    setWeb(v);
    api.setWebSearch(v);
  };

  const download = (id: string) => {
    setDownloads((d) => ({ ...d, [id]: { id, done: 0, total: 0, bytesPerSec: 0, state: "downloading", eta: 0 } }));
    api.download(id).catch((e) => {
      toast(errText(e));
      setDownloads((d) => { const n = { ...d }; delete n[id]; return n; });
    });
  };

  const saveSettings = async (s: Settings) => {
    try {
      const saved = await api.saveSettings(s);
      setSettings(saved);
      setWeb(saved.webSearch);
    } catch (e) { toast(errText(e)); }
  };

  if (!boot || !settings) {
    return <div className="app"><div className="titlebar" /><div /></div>;
  }

  const busyChats = new Set(Object.keys(live));
  const currentLive = chatId ? live[chatId] : undefined;
  const loadModel = async (id: string, options: Settings["modelOptions"]) => {
    const updated = await api.saveSettings({ ...settings, defaultModel: id, modelOptions: options });
    setSettings(updated);
    setModelId(id);
    await api.prepareModel(id);
    refreshModels();
  };
  const composer = (
    <Composer
      chatId={chatId}
      mode={mode}
      onMode={setMode}
      projects={projects}
      onAdded={(f) => setProjects((ps) => (ps.some((x) => x.id === f.id) ? ps : [...ps, f]))}
      onRemoved={(id) => { setProjects((ps) => ps.filter((x) => x.id !== id)); refreshHistory(); }}
      settings={settings}
      onLoad={loadModel}
      progress={currentLive?.progress}
      compactions={chat?.compactions ?? 0}
      draft={draft}
      onDraft={setDraft}
      pending={pending}
      onRemovePending={(id) => setPending((p) => p.filter((f) => f.id !== id))}
      onAddPending={(f) => setPending((p) => [...p, ...f])}
      onSend={(t) => send(t)}
      busy={!!currentLive}
      onStop={() => { if (chatId) { stopped.current.add(chatId); api.stop(chatId); } }}
      web={web}
      onWeb={setWebSearch}
      sheet={sheet}
      onSheet={setSheet}
      models={models}
      modelId={modelId}
      seesPictures={seesPictures}
      onModel={(id) => { setModelId(id); api.setDefaultModel(id).then(setSettings); api.prepareModel(id); }}
      onManageModels={() => setView("models")}
      usage={{
        used: chatId ? usage[chatId]?.used ?? chat?.lastTokens ?? 0 : 0,
        max: (engine.modelId === modelId && engine.nCtx) || settings.modelOptions?.[modelId]?.context || (chatId && usage[chatId]?.max) || chat?.lastLimit || 0,
      }}
      prefill={prefill}
      homeMode={!chat}
      dragging={dragging}
      adding={adding}
      onError={toast}
      queue={chatId ? queue[chatId] ?? [] : []}
      onRemoveQueued={(id) => chatId && setQueue((qs) => ({ ...qs, [chatId]: (qs[chatId] ?? []).filter((q) => q.id !== id) }))}
      onSchedule={openScheduler}
    />
  );

  let main: React.ReactElement;
  if (view === "scheduled") {
    main = <SchedulePage tasks={schedules} chats={chats}
      onNew={() => setEditor({ chatId: null, web, sheet, modelId })}
      onEdit={(t) => setEditor({ task: t, chatTitle: chats.find((c) => c.id === t.chatId)?.title })}
      onOpenChat={openChat} onError={toast} />;
  } else if (view === "data") {
    main = <DataPage onError={toast} onDeleted={() => {
      // Forget everything about the old conversations, here as well as on disk.
      newChat();
      setMode(chatDefaults);
      setProjects([]);
      setHistory([]);
      setChats([]);
      setFolders([]);
      setLive({});
      setUsage({});
      setQueue({});
      setSchedules([]);
      setDraft("");
      setView("data");
      api.getSettings().then((s) => { setSettings(s); }).catch(() => {});
      toast("Your data has been deleted.", "info");
    }} />;
  } else if (view === "library") {
    main = <LibraryPage onImage={setLightbox} onError={toast} />;
  } else if (view === "models") {
    main = <ModelsPage onLoad={setLoadId} models={models} hardware={boot.hardware} downloads={downloads} defaultId={settings.defaultModel}
      onDownload={download} onCancel={(id) => api.cancelDownload(id)}
      onDelete={(id) => api.deleteModel(id).catch((e) => toast(errText(e)))}
      onAddOwn={() => api.addCustomModel()
        .then((m) => {
          if (m) toast(m.pictureReader || m.speedUp
            ? `Now using “${m.title}”. Beside it on this page you can download files that ${m.pictureReader ? "let it see pictures" : ""}${m.pictureReader && m.speedUp ? " and " : ""}${m.speedUp ? "make it faster (its MTP file)" : ""}.`
            : `Now using “${m.title}”. You can switch models any time from the box where you type.`, "info");
        })
        .catch((e) => toast(errText(e)))}
      onHelper={(id, role) => api.downloadHelper(id, role).catch((e) => toast(errText(e)))}
      onDefault={(id) => { setModelId(id); api.setDefaultModel(id).then((s) => { setSettings(s); refreshModels(); }); }} />;
  } else if (view === "settings") {
    main = <SettingsPage settings={settings} version={boot.version} onSave={saveSettings} onError={toast} />;
  } else if (installed.length === 0) {
    main = <Welcome options={recommendation} hardware={boot.hardware} downloads={downloads}
      onDownload={download} onCancel={(id) => api.cancelDownload(id)} onSeeAll={() => setView("models")} />;
  } else if (!chat) {
    main = mode.coding ? (
      <div className="home fade-in coding-home">
        <ArtTitle />
        <p className="muted"></p>
        {composer}
      </div>
    ) : <Home onPick={pickSuggestion}>{composer}</Home>;
  } else {
    main = (
      <>
        <ChatView chat={chat} live={currentLive} showThinking={settings.showThinking}
          onRedo={() => sendTo({ chatId, mode, text: "", attachments: [], web, sheet, regenerate: true })} onImage={setLightbox} onError={toast}
          onMarkup={(src, caption) => setMarkup({ src, caption, chatId: chat.id })}
          onWatch={chat.coding ? () => askPanel({ watch: true }) : undefined} />
        {composer}
      </>
    );
  }

  return (
    <UndoProvider entries={history} refresh={refreshHistory} toast={toast}>
    <div className="app">
      <TitleBar platform={boot.platform} mode={mode} onMode={(next) => {
        setView("chat");
        if (next.coding === mode.coding) return;
        if (chatId) newChat();
        setSheet(false);
        setMode(defaultMode(next.coding));
      }} title={view === "chat" && chat ? chat.title : ""} onToggleSidebar={() => setCollapsed((c) => !c)}
        tasks={view === "chat" ? latestTasks(chat, currentLive) : null} working={!!currentLive}
        // In coding mode the IDE button is always there: with folders chosen it
        // opens them, and with none it lists every project to pick from.
        editorProjects={view === "chat" && mode.coding
          ? (() => { const chosen = projects.filter((p) => mode.folders.includes(p.id)); return chosen.length ? chosen : projects; })()
          : undefined}
        idePicker={view === "chat" && mode.coding && !projects.some((p) => mode.folders.includes(p.id))}
        onError={toast}
        onProjectAdded={(f) => setProjects((ps) => (ps.some((x) => x.id === f.id) ? ps : [...ps, f]))}
        watched={watched} controlled={!!settings.phoneControl} panel={panel} onPanel={view === "chat" && mode.coding ? () => { setPanel((p) => !p); setPanelUsed(true); } : undefined} />
      <div className={`shell ${collapsed ? "collapsed" : ""}`}>
        <Sidebar
          // Each mode lists only its own chats.
          view={view} chats={chats.filter((c) => !!c.coding === mode.coding)} activeChatId={chatId} busyChats={busyChats} engine={engine} models={models}
          onNewChat={newChat} onOpenChat={openChat} onView={setView}
          onNewChatIn={(folderId) => { newChat(); setNewIn(folderId); }}
          newChatIn={view === "chat" && !chatId ? newIn : null}
          onRename={(id, t) => api.renameChat(id, t).then(() => refreshChats())}
          onPin={(id, p) => api.pinChat(id, p).then(() => refreshChats()).catch((e) => toast(errText(e)))}
          onDelete={(id) => api.deleteChat(id).then(() => { if (id === chatId) newChat(); refreshChats(); })}
          onSearch={(q) => { setQuery(q); refreshChats(q); }}
          // Folders too: a folder made in one mode never shows in the other.
          folders={folders.filter((f) => !!f.coding === mode.coding)}
          onNewFolder={(name) => api.createChatFolder(name, mode.coding).then((f) => { refreshFolders(); return f; }).catch((e) => { toast(errText(e)); return undefined; })}
          onRenameFolder={(id, name) => api.renameChatFolder(id, name).then(refreshFolders).catch((e) => toast(errText(e)))}
          onDeleteFolder={(id) => api.deleteChatFolder(id).then(() => {
            setNewIn((f) => (f === id ? null : f));
            refreshFolders();
            refreshChats();
          }).catch((e) => toast(errText(e)))}
          onMoveChat={(id, folderId) => {
            // Move it straight away on screen; the list is reloaded to match the disk.
            setChats((cs) => cs.map((c) => (c.id === id ? { ...c, folder: folderId || undefined } : c)));
            api.moveChatToFolder(id, folderId).catch((e) => toast(errText(e))).finally(() => refreshChats());
          }}
          scheduledCount={schedules.filter((t) => t.enabled).length}
        />
        <main className="main">
          <RunContext value={mode.coding ? runner : null}>{main}</RunContext>
          {dragging && view === "chat" && installed.length > 0 && <div className="drop-overlay">Drop files to add them to your message</div>}
        </main>
        {panelUsed && <SidePanel shown={panel && view === "chat" && mode.coding} sidebar={collapsed ? 0 : 268} chatId={chatId} working={!!currentLive}
          projects={chatProjects} request={panelRequest} onRan={refreshRan} onClose={() => setPanel(false)} onError={toast} />}
      </div>
      {runWhere && <Menu anchor={runWhere.at} onClose={() => setRunWhere(null)} align="right" width={230}>
        <div className="menu-title label">Run it in</div>
        {chatProjects.map((p) => <button key={p.id} title={p.path} onClick={() => askPanel({ commands: runWhere.commands, project: p, chat: chatId ?? "" })}><IFolder size={16} /><span className="grow">{p.name}</span></button>)}
      </Menu>}
      <Toasts items={toasts} onDismiss={(id) => setToasts((t) => t.filter((x) => x.id !== id))} />
      {loadId && installed.some((m) => m.model.id === loadId) && <LoadOptions
        p={{ settings, models, modelId: loadId, onLoad: loadModel, busy: busyChats.size > 0, onError: toast }}
        close={() => setLoadId("")} />}
      {lightbox && <Lightbox src={lightbox} onClose={() => setLightbox(null)} />}
      {markup && markup.chatId === chatId && <Markup src={markup.src} caption={markup.caption} busy={!!live[markup.chatId]}
        onSend={sendMarkup} onClose={() => setMarkup(null)} onError={toast} />}
      {editor && (
        <ScheduleEditor init={editor} onClose={() => setEditor(null)} onSaved={(t) => {
          const fromBox = !editor.task && !!editor.prompt;
          setEditor(null);
          if (fromBox) setPrefill({ text: "", n: Date.now() });
          toast(`Scheduled for ${friendlyTime(new Date(t.next))}. You'll find it under Scheduled.`, "info");
        }} />
      )}
    </div>
    </UndoProvider>
  );
}
