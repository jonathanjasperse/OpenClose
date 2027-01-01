import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import type {
  Bootstrap, Chat, ChatEvent, ChatFolder, ChatState, ChatSummary, DownloadProgress, EngineState, Goal, HistoryEntry, LibFile, Live, Message, ModelInfo,
  Mode, ModeName, Project, QueuedMessage, RemoteModel, ScheduledTask, Settings, Skill, ToMain, WindowClosed, UpdateInfo,
} from "./lib/types";
import { api, errText, offFileDrop, on, onFileDrop, ownWindow, separate } from "./lib/api";
import { add, isChat, itemsOf, remove, type Item, type Side } from "./lib/layout";
import { defaultMode, kindOf } from "./lib/mode";
import { picked, picks } from "./lib/pick";
import { playAsk, playDone } from "./lib/sound";
import { RunContext, type Runner } from "./lib/run";
import { latestTasks } from "./lib/tasks";
import { setTheme } from "./lib/theme";
import { LoadOptions } from "./components/LoadOptions";
import { startLayout, Workspace, type ChatPlace, type Spot, type WorkspaceHandle } from "./components/Workspace";
import { TitleBar } from "./components/TitleBar";
import { Sidebar, type View } from "./components/Sidebar";
import { Composer } from "./components/Composer";
import { ChatView } from "./components/ChatView";
import { ArtTitle, Home, type Suggestion } from "./components/Home";
import { UndoProvider } from "./components/History";
import { Welcome } from "./components/Welcome";
import { UpdateNotice } from "./components/Update";
import { putOff, showNotice } from "./lib/update";
import { DataPage, LibraryPage, ModelsPage, SettingsPage } from "./components/Pages";
import { SkillsPage } from "./components/Skills";
import { ContactsPage } from "./components/Contacts";
import { AgentHome } from "./components/Agent";
import { friendlyTime, goalOn } from "./lib/goal";
import { IFolder } from "./components/Icons";
import { Lightbox, Menu, Toasts, type Toast } from "./components/Popover";
import { Markup } from "./components/Markup";
import { ScheduleEditor, SchedulePage, type EditorInit } from "./components/Schedule";

interface SendOpts {
  /** The place on screen it is sent from. */
  place: Item;
  mode: Mode;
  chatId: string | null;
  text: string;
  attachments: LibFile[];
  web: boolean;
  sheet: boolean;
  skills?: string[];
  regenerate?: boolean;
  /** The chat folder a brand-new chat goes in. */
  folder?: string;
}

/** What one place on screen shows: a chat, or a new one, and what is in its
 *  message box. */
interface Conv {
  chatId: string | null;
  chat: Chat | null;
  mode: Mode;
  pending: LibFile[];
  draft: string;
  sheet: boolean;
  /** IDs of the skills chosen for the message being written. */
  skills: string[];
  prefill?: { text: string; n: number };
  /** The folder whose + started the new chat here. The chat is filed there
   *  once its first message makes it. */
  newIn: string | null;
}
const blank = (kind: ModeName = "chat"): Conv => ({ chatId: null, chat: null, mode: defaultMode(kind), pending: [], draft: "", sheet: false, skills: [], newIn: null });
const FIRST = "chat:1";
const NONE = {};

/** The app's main window, or with `own`, the window of one chat. */
export default function App({ own }: { own?: ChatState }) {
  // Several chats can be side by side, each in a place of its own. The
  // sidebar and the title bar are for the one used last.
  const [convs, setConvs] = useState<Record<Item, Conv>>(() => ({ [FIRST]: own
    ? { ...blank(), chatId: own.chatId, mode: own.mode ?? defaultMode("chat"), pending: own.pending, draft: own.draft, sheet: !!own.sheet, skills: own.skills ?? [] } : blank() }));
  const convsRef = useRef(convs);
  convsRef.current = convs;
  const [tree, setTree] = useState(() => startLayout(FIRST));
  const [focused, setFocus] = useState<Item>(FIRST);
  const focus = convs[focused] ? focused : Object.keys(convs)[0];
  const cur = convs[focus];
  const { mode, chatId, chat } = cur;
  const nextPlace = useRef(2);
  const work = useRef<WorkspaceHandle>(null);
  const patch = useCallback((place: Item, to: Partial<Conv> | ((c: Conv) => Partial<Conv>)) =>
    setConvs((cs) => (cs[place] ? { ...cs, [place]: { ...cs[place], ...(typeof to === "function" ? to(cs[place]) : to) } } : cs)), []);
  const placeOf = useCallback((chat: string) => Object.keys(convsRef.current).find((p) => convsRef.current[p].chatId === chat), []);
  /** Changes a chat wherever it is on screen, if it still is. */
  const patchChat = useCallback((id: string, to: (c: Chat | null) => Chat | null) => setConvs((cs) => {
    const place = Object.keys(cs).find((p) => cs[p].chatId === id);
    return place ? { ...cs, [place]: { ...cs[place], chat: to(cs[place].chat) } } : cs;
  }), []);
  const reload = useCallback((id: string) => api.getChat(id).then((c) => {
    patchChat(id, () => c);
    const place = placeOf(id);
    if (place && c.effort) patch(place, (now) => ({ mode: { ...now.mode, effort: c.effort! } })); // the phone may have changed it
  }).catch(() => {}), [patchChat, patch, placeOf]);
  // Folders belong to one mode, so switching modes forgets the new chat's.
  const setMode = (place: Item, next: Mode) => {
    const { chatId, mode } = convsRef.current[place];
    patch(place, (c) => ({ mode: next, newIn: kindOf(next) === kindOf(c.mode) ? c.newIn : null }));
    // Each chat keeps its thinking level.
    if (chatId && next.effort !== mode.effort && kindOf(next) === kindOf(mode)) api.setChatEffort(chatId, next.effort).catch((e) => toast(errText(e)));
  };
  // Chats that are in a window of their own, by the window's ID.
  const [windows, setWindows] = useState<Record<string, string>>({});
  const windowsRef = useRef(windows);
  windowsRef.current = windows;
  const windowOf = (chat: string) => Object.keys(windowsRef.current).find((w) => windowsRef.current[w] === chat);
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
  const [live, setLive] = useState<Record<string, Live>>(own?.live ? { [own.chatId]: own.live } : {});
  const [usage, setUsage] = useState<Record<string, { used: number; max: number }>>(own?.usage ? { [own.chatId]: own.usage } : {});
  const [web, setWeb] = useState(false);
  // What agent chats were left on to do, by chat.
  const [goals, setGoals] = useState<Record<string, Goal>>({});
  const goalsRef = useRef(goals);
  goalsRef.current = goals;
  const [modelId, setModelId] = useState("");
  const [remote, setRemote] = useState<RemoteModel[]>([]); // models that run elsewhere
  const loadsNext = useRef<string>(undefined); // the model that waits for a reply to end
  const [downloads, setDownloads] = useState<Record<string, DownloadProgress>>({});
  const [toasts, setToasts] = useState<Toast[]>([]);
  const [update, setUpdate] = useState<UpdateInfo>({ version: "", size: 0, page: "", state: "" }); // a newer OpenClose
  const [collapsed, setCollapsed] = useState(false);
  // The browser and terminals in coding mode. `asked` is the chat in another
  // window that they were opened for, which they show until another chat here
  // is used.
  const [panel, setPanel] = useState(false);
  const [asked, setAsked] = useState<{ chat: string; from: string } | null>(null);
  // A command the user clicked Run on in a chat with several projects, while
  // a menu at that button asks where to run it.
  const [runWhere, setRunWhere] = useState<{ commands: string[]; at: HTMLElement; chat: string; projects: Project[] } | null>(null);
  const [watched, setWatched] = useState(false); // by the paired phone
  const [dragging, setDragging] = useState(false);
  const [adding, setAdding] = useState<Record<Item, number>>({}); // files being read after a drop
  const [lightbox, setLightbox] = useState<{ src: string; chat?: string } | null>(null);
  const [markup, setMarkup] = useState<{ src: string; caption?: string; chatId: string } | null>(null);
  const [query, setQuery] = useState("");

  const finished = useRef(new Set<string>());
  // Messages written while the AI was answering, per chat.
  const [queue, setQueue] = useState<Record<string, QueuedMessage[]>>(own?.queue.length ? { [own.chatId]: own.queue } : {});
  const queueRef = useRef(queue);
  queueRef.current = queue;
  const flushRef = useRef<(chatId: string) => void>(() => {});
  const stopped = useRef(new Set<string>()); // chats whose reply the user stopped
  const [schedules, setSchedules] = useState<ScheduledTask[]>([]);
  const [editor, setEditor] = useState<EditorInit | null>(null);
  const [skills, setSkills] = useState<Skill[]>([]);

  const theme = settings?.theme;
  const known = !!settings;
  useEffect(() => { if (known) setTheme(theme); }, [known, theme]);

  const toast = useCallback((text: string, kind: Toast["kind"] = "error") => {
    const id = Date.now() + Math.random();
    setToasts((t) => [...t, { id, text, kind }]);
    // Errors stay up longer so they can't be missed (click to dismiss).
    setTimeout(() => setToasts((t) => t.filter((x) => x.id !== id)), kind === "error" ? 15000 : 6500);
  }, []);

  // The Run button on a command in a coding reply, and Watch on one the AI
  // is running: both show it in the side panel.
  // A chat in its own window asks the main one, where the panel is.
  const showTools = () => { setRunWhere(null); setView("chat"); setPanel(true); };
  const runIn = (project: Project, commands: string[], chat: string) => {
    if (own) { ownWindow.tellMain({ run: { commands, project: project.id, chat } }); setRunWhere(null); return; }
    showTools();
    work.current?.run({ commands, chat }, project);
  };
  const watch = (chat: string) => {
    if (own) { ownWindow.tellMain({ watch: chat }); return; }
    showTools();
    work.current?.watch();
  };
  const runFrom = (place: Item, commands: string[], at: HTMLElement) => {
    const c = convsRef.current[place];
    const mine = projects.filter((p) => c?.mode.folders.includes(p.id));
    if (mine.length > 1) setRunWhere({ commands, at, chat: c.chatId ?? "", projects: mine });
    else if (mine.length) runIn(mine[0], commands, c.chatId ?? "");
    else toast("Choose this chat's project folder first, so the command runs in the right place.");
  };
  const runRef = useRef(runFrom);
  runRef.current = runFrom;
  const askRun = useCallback((place: Item, commands: string[], at: HTMLElement) => runRef.current(place, commands, at), []);
  // Which commands of each chat on screen the user ran before, and when.
  const [ran, setRan] = useState<Record<string, Record<string, number>>>({});
  const refreshRan = useCallback((chat: string) => {
    api.ranCommands(chat).then((when) => setRan((r) => ({ ...r, [chat]: when ?? {} }))).catch(() => {});
  }, []);
  const codingChats = Object.values(convs).filter((c) => c.mode.coding && c.chatId).map((c) => c.chatId).join(" ");
  useEffect(() => { for (const id of codingChats.split(" ")) if (id) refreshRan(id); }, [codingChats, refreshRan]);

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
      setRemote(b.remote ?? []);
      setRecommendation(b.recommendation ?? []);
      setChats(b.chats ?? []);
      refreshFolders();
      api.skills().then(setSkills).catch(() => {});
      api.goals().then((g) => {
        goalsRef.current = g ?? {};
        setGoals(goalsRef.current);
        if (own) patch(FIRST, (c) => ({ mode: { ...c.mode, goal: c.mode.goal || goalOn(goalsRef.current[own.chatId]) } }));
      }).catch(() => {});
      setEngine(b.engine);
      setWeb(b.settings.webSearch);
      setModelId(b.settings.defaultModel);
      // The main window has loaded the model already.
      if (own) { reload(own.chatId).then(() => ownWindow.ready()).catch((e) => toast(errText(e))); return; }
      api.listSchedules().then((l) => setSchedules(l ?? [])).catch(() => {});
      api.update().then(setUpdate).catch(() => {});
      // Warm up the default model so the first answer comes quickly.
      if ((b.models ?? []).some((m) => m.installed)) api.prepareModel(b.settings.defaultModel);
    }).catch((e) => toast(errText(e)));
  }, [toast, refreshHistory]); // eslint-disable-line react-hooks/exhaustive-deps

  // ---- events from Go
  const closing = useRef((_: WindowClosed) => {});
  const said = useRef((_: ToMain) => {});
  const leave = useRef((_back: boolean) => {});
  const dropChats = useRef((_: string[]) => {});
  useEffect(() => {
    const offs = [
      on<string>("phone-change", (id) => {
        api.projects().then((list) => setProjects(list ?? []));
        api.listChats("").then((l) => setChats(l ?? []));
        if (id && placeOf(id)) reload(id);
        refreshHistory();
      }),
      on<{ chat: string; command: string }>("phone-ran", ({ chat, command }) => {
        refreshRan(chat);
        toast(`Your phone ran: ${command.split("\n").join(" && ")}`);
      }),
      on<string[]>("chats-deleted", (ids) => dropChats.current(ids)), // on the phone
      on<ChatEvent>("chat", (e) => {
        if (e.type === "title") {
          setChats((cs) => cs.map((c) => (c.id === e.chatId ? { ...c, title: e.title ?? c.title } : c)));
          patchChat(e.chatId, (c) => c && { ...c, title: e.title ?? c.title });
          return;
        }
        if (e.type === "usage") {
          setUsage((u) => ({ ...u, [e.chatId]: { used: e.used ?? 0, max: e.max ?? 0 } }));
          return;
        }
        if (e.type === "goal") {
          const { [e.chatId]: _, ...others } = goalsRef.current;
          goalsRef.current = e.goal ? { ...others, [e.chatId]: e.goal } : others;
          setGoals(goalsRef.current);
          const place = placeOf(e.chatId);
          if (place) patch(place, (c) => ({ mode: { ...c.mode, goal: goalOn(e.goal) } }));
          return;
        }
        if (e.type === "done") {
          finished.current.add(e.messageId);
          setLive((l) => { const n = { ...l }; delete n[e.chatId]; return n; });
          // Chime as the chat's light goes out, but not when the user pressed
          // Stop, nor when a waiting message will start the next reply at once.
          // One in its own window chimes there. An agent that goes on with its
          // goal by itself is quiet until it needs the user or is done.
          const goesOn = ["working", "waiting"].includes(goalsRef.current[e.chatId]?.state);
          if (!goesOn && !stopped.current.delete(e.chatId) && !queueRef.current[e.chatId]?.length && !windowOf(e.chatId)) playDone();
          if (e.max) setUsage((u) => ({ ...u, [e.chatId]: { used: e.used ?? 0, max: e.max ?? 0 } }));
          if (placeOf(e.chatId)) {
            // Put the saved reply in place of the live one in the same update.
            // Waiting for getChat left the page without the reply for a
            // moment, so it shrank and the scroll position jumped.
            const saved = e.message;
            if (saved) {
              patchChat(e.chatId, (c) => (c && !c.messages.some((m) => m.id === saved.id)
                ? { ...c, messages: [...c.messages, saved] } : c));
            }
            reload(e.chatId);
          }
          api.listChats("").then((l) => setChats(l ?? []));
          if (e.message?.actions?.some((a) => a.change || a.changes)) refreshHistory();
          // Send the next waiting message for this chat, if any.
          setTimeout(() => flushRef.current(e.chatId), 30);
          return;
        }
        if (e.type === "error") return; // shown inside the reply
        if (e.type === "approval" && !windowOf(e.chatId)) playAsk();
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
        if (next.next && next.next !== loadsNext.current && here()) {
          toast("The model you chose loads when the reply being written is done. To switch right away, stop that reply.", "info");
        }
        loadsNext.current = next.next;
        // A known cause is explained by the engine itself; otherwise suggest the usual fixes.
        if (next.status === "error" && here()) toast(next.hint || "The model couldn't start. If you changed its Advanced model settings, choose Reset to Auto there. Otherwise, try another model on the AI models page.");
      }),
      on<string>("notice", (m) => { if (here()) toast(m); }),
      on<Settings>("settings", (s) => { setSettings(s); setWeb(s.webSearch); setModelId(s.defaultModel); }),
      on<RemoteModel[]>("remote", (list) => setRemote(list ?? [])),
      on("projects", () => { api.projects().then((list) => setProjects(list ?? [])).catch(() => {}); refreshHistory(); }),
      on<WindowClosed>("window-closed", (w) => closing.current(w)),
      on<string>("window-said", (text) => said.current(JSON.parse(text))),
      on("close-requested", () => leave.current(false)),
      // This window opened in the middle of a reply, or just after it.
      on<(Message & { status: string; approval?: ChatEvent; used: number; max: number }) | null>("live", (now) => {
        const id = own!.chatId;
        if (!now) {
          setLive({});
          reload(id);
          setTimeout(() => flushRef.current(id), 30);
          return;
        }
        setLive((l) => {
          const had = l[id];
          const started = had?.started ?? Date.now();
          return { [id]: {
            ...had, chatId: id, assistantId: now.id, status: now.status, approval: now.approval, actions: now.actions, sources: now.sources ?? [],
            thinking: now.thinking ?? "", content: now.content ?? "", started,
            thinkStart: now.thinking ? had?.thinkStart ?? started : undefined, thinkEnd: now.thinking && now.content ? had?.thinkEnd ?? Date.now() : undefined,
          } };
        });
      }),
      on<boolean>("phone-screen", setWatched),
      on<string[]>("memory", (saved) => toast(`Remembered for next time: ${saved.join(" ")} You can change this under Memory in Settings.`, "info")),
      on<{ name: string; what: string } | null>("skills", (change) => {
        api.skills().then(setSkills).catch(() => {});
        if (!change || !here()) return;
        toast(change.what === "added" ? `Learned a new skill: “${change.name}”. You can read and change it under Skills.`
          : change.what === "changed" ? `Improved the skill “${change.name}”. The version before it is kept under Skills.`
          : `The AI suggests a skill: “${change.name}”. It isn't used until you accept it under Skills.`, "info");
      }),
      on<ScheduledTask[]>("schedules", (l) => setSchedules(l ?? [])),
      on<{ title: string; chatId: string; error?: string }>("schedule-run", (r) => {
        if (r.error) toast(`Scheduled message "${r.title}" couldn't be sent: ${r.error}`);
        else toast(`Sent your scheduled message: "${r.title}"`, "info");
        api.listChats("").then((l) => setChats(l ?? []));
        if (r.chatId && placeOf(r.chatId)) reload(r.chatId);
      }),
      on<DownloadProgress>("download", (p) => {
        setDownloads((d) => ({ ...d, [p.id]: p }));
        if (p.state === "error") toast(p.error || "The download stopped.");
      }),
      on<UpdateInfo>("update", setUpdate),
      on<ModelInfo[]>("models", () => { refreshModels(); api.getSettings().then((s) => { setSettings(s); setModelId(s.defaultModel); }); }),
    ];
    return () => offs.forEach((off) => off());
  }, [refreshModels, refreshHistory, toast, own, patchChat, placeOf, reload]);

  // ---- drag & drop files anywhere
  const focusRef = useRef(focus);
  focusRef.current = focus;
  useEffect(() => {
    onFileDrop(async (paths, x, y) => {
      setDragging(false);
      // They go to the chat they were dropped on.
      const place = document.elementFromPoint(x, y)?.closest<HTMLElement>("[data-place]")?.dataset.place ?? focusRef.current;
      const count = (by: number) => setAdding((n) => ({ ...n, [place]: (n[place] ?? 0) + by }));
      count(1);
      try {
        const files = await api.importFiles(paths);
        if (files?.length) patch(place, (c) => ({ pending: [...c.pending, ...files] }));
      } catch (e) { toast(errText(e)); }
      finally { count(-1); }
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
  }, [toast, patch]);

  // ---- keyboard shortcuts
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "n") { e.preventDefault(); if (!own) newChat(); }
      // Find works in an open chat (ChatView). Elsewhere, keep the webview's
      // own find bar from appearing. On a Mac, Ctrl+F stays a text shortcut.
      const mac = /Mac|iPhone|iPad/.test(navigator.platform);
      if ((mac ? e.metaKey : e.ctrlKey) && e.key.toLowerCase() === "f") e.preventDefault();
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  });

  const installed = useMemo(() => picks(models, remote), [models, remote]);
  // The model the message box shows, the chosen one or else the first there
  // is, and whether it can see pictures: as loaded, or else as its files say.
  const shownModel = picked(installed, modelId);
  const away = shownModel?.away;
  const seesPictures = !shownModel || (engine.modelId === shownModel.id && engine.status === "ready" ? engine.vision : shownModel.vision);

  // While the user types to a coding chat, the engine reads what comes before
  // the message. On a processor that is most of the wait for the first reply.
  const typing = cur.mode.coding && !!cur.draft.trim() && !(cur.chatId && live[cur.chatId]);
  const readyFor = engine.status === "ready" && engine.modelId === shownModel?.id ? engine.modelId : "";
  const typedIn = [cur.chatId, cur.mode.permission, ...cur.mode.folders].join(" ");
  useEffect(() => {
    if (!typing || !readyFor || !cur.mode.folders.length) return;
    const soon = setTimeout(() => void api.readAhead(cur.chatId ?? "", readyFor, cur.mode), 300);
    return () => clearTimeout(soon);
    // The thinking level is left out: with most models it comes after the message.
  }, [typing, readyFor, typedIn]);

  const modeOf = (c: Chat): Mode => {
    const start = defaultMode(kindOf(c), c.folders ?? []);
    return { ...start, effort: c.effort || start.effort, goal: goalOn(goalsRef.current[c.id]) };
  };
  /** A chat as a place shows it, or null when it can't be opened. */
  const load = async (id: string) => {
    try {
      const c = await api.getChat(id);
      return { chatId: id, chat: c, mode: modeOf(c), sheet: !!c.sheetMode, newIn: null };
    } catch (e) { toast(errText(e)); return null; }
  };
  /** Shows a chat: where it is open already, or else in the place in use. */
  const openChat = async (id: string, place = focus) => {
    const window = windowOf(id);
    if (window) { api.frontWindow(window); return; }
    setView("chat");
    const there = placeOf(id);
    if (there) { setFocus(there); return; }
    const c = await load(id);
    if (!c) return;
    patch(place, c);
    setFocus(place);
  };

  function newChat(place = focus, folder: string | null = null) {
    setView("chat");
    patch(place, (c) => ({ ...blank(kindOf(c.mode)), draft: c.draft, prefill: c.prefill, skills: c.skills, newIn: folder }));
  }

  // ---- chats side by side and in their own windows
  const openBeside = async (id: string, next: Item, side: Side) => {
    if (windowOf(id) || placeOf(id) || side === "middle") { openChat(id, next); return placeOf(id); }
    const c = await load(id);
    if (!c || placeOf(id)) return placeOf(id);
    const place = `chat:${nextPlace.current++}`;
    setConvs((cs) => ({ ...cs, [place]: { ...blank(), ...c } }));
    setTree((t) => (itemsOf(t).includes(next) ? add(t, place, next, side) : add(t, place, itemsOf(t).find(isChat)!, side)));
    setView("chat");
    setFocus(place);
    return place;
  };
  /** Takes a chat off the screen. The last place stays, with a new chat. */
  const closePlace = (place: Item) => {
    const others = Object.keys(convsRef.current).filter((p) => p !== place);
    if (!others.length) { newChat(place); return; }
    setTree((t) => remove(t, place) ?? t);
    setConvs(({ [place]: _, ...rest }) => rest);
    if (focus === place) setFocus(others[others.length - 1]);
  };
  dropChats.current = (ids) => {
    const places = ids.flatMap((id) => placeOf(id) ?? []);
    // One place always stays, with a new chat in it.
    if (places.length && places.length === Object.keys(convsRef.current).length) patch(places.shift()!, (c) => ({ ...blank(kindOf(c.mode)), draft: c.draft }));
    places.forEach(closePlace);
    refreshChats();
  };
  const giveWindow = async (id: string, spot?: Spot) => {
    const open = windowOf(id);
    if (open) { api.frontWindow(open); return; }
    const place = placeOf(id), c = place ? convs[place] : undefined;
    const waiting = queueRef.current[id] ?? [];
    const state: ChatState = {
      chatId: id, mode: c?.mode, sheet: c?.sheet, draft: c?.draft ?? "", pending: c?.pending ?? [], skills: c?.skills,
      queue: waiting, live: live[id], usage: usage[id],
    };
    try {
      if (!c) {
        const saved = await api.getChat(id);
        state.mode = modeOf(saved);
        state.sheet = !!saved.sheetMode;
      }
      setQueue((qs) => ({ ...qs, [id]: [] })); // they send from there now
      const window = await api.openWindow({
        kind: "chat", chat: id, title: c?.chat?.title || chats.find((x) => x.id === id)?.title || "New chat",
        state: JSON.stringify(state), dropped: !!spot, x: Math.round(spot?.x ?? 0), y: Math.round(spot?.y ?? 0),
      });
      setWindows((w) => ({ ...w, [window]: id }));
      if (place) { patch(place, { draft: "", pending: [], skills: [] }); closePlace(place); }
    } catch (e) {
      setQueue((qs) => ({ ...qs, [id]: [...waiting, ...(qs[id] ?? [])] }));
      toast(errText(e));
    }
  };
  closing.current = async (w) => {
    if (w.kind !== "chat") { work.current?.takeBack(w.id, w.kind, w.state); return; }
    const { [w.id]: _, ...left } = windowsRef.current;
    windowsRef.current = left; // it can open here from now on
    setWindows(left);
    const s: ChatState | null = w.state ? JSON.parse(w.state) : null;
    if (!s) return;
    if (s.queue.length) {
      queueRef.current = { ...queueRef.current, [w.chat]: [...s.queue, ...(queueRef.current[w.chat] ?? [])] };
      setQueue(queueRef.current);
      setTimeout(() => flushRef.current(w.chat), 30);
    }
    // Closed with nothing unfinished, it is simply in the list again.
    if (!s.back && !s.draft.trim() && !s.pending.length && !s.skills?.length) return;
    let place = placeOf(w.chat);
    if (!place) {
      const c = convsRef.current[focus];
      const free = !c.chatId && !c.draft.trim() && !c.pending.length;
      place = free || !work.current?.fits(focus) ? focus : undefined;
      if (place) await openChat(w.chat, place);
      else place = await openBeside(w.chat, focus, "right");
    }
    if (place) patch(place, (c) => ({
      mode: s.mode ?? c.mode, sheet: !!s.sheet, skills: [...new Set([...c.skills, ...(s.skills ?? [])])], pending: [...c.pending, ...s.pending], draft: [c.draft, s.draft].filter((t) => t.trim()).join("\n\n"),
    }));
  };
  /** Settings, at the servers and services AI models can run on. */
  const openServices = () => {
    setView("settings");
    setTimeout(() => document.getElementById("ai-elsewhere")?.scrollIntoView({ block: "start" }), 60);
  };
  said.current = (message) => {
    const from = (chat: string) => setAsked({ chat, from: `${focus} ${chatId}` });
    if ("run" in message) {
      const project = projects.find((p) => p.id === message.run.project);
      if (project) { from(message.run.chat); runIn(project, message.run.commands, message.run.chat); }
    } else if ("watch" in message) { from(message.watch); watch(message.watch); }
    else if ("page" in message) {
      if (!anyCoding) from("");
      showTools();
      work.current?.showPage(message.page);
    } else if ("printed" in message) work.current?.printed(message.printed);
    else if ("services" in message) openServices();
    else setView("skills" in message ? "skills" : "models");
  };
  leave.current = (back) => {
    const c = convsRef.current[FIRST];
    const state: ChatState = { chatId: own!.chatId, mode: c.mode, sheet: c.sheet, draft: c.draft, pending: c.pending, skills: c.skills, queue: queueRef.current[own!.chatId] ?? [], back };
    ownWindow.leave(state);
  };

  const sendTo = async (o: SendOpts) => {
    const sent = Date.now();
    try {
      const res = await api.send({
        chatId: o.chatId ?? "", text: o.text, attachmentIds: o.attachments.map((f) => f.id), webSearch: o.web,
        sheetMode: o.sheet, modelId, regenerate: !!o.regenerate, skillIds: o.skills ?? [], ...o.mode,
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
      if (res.isNew) {
        // A brand-new chat started from the home screen: open it.
        if (convsRef.current[o.place]?.chatId === null) {
          const opened = await api.getChat(res.chatId);
          patch(o.place, (c) => (c.chatId === null ? { chatId: res.chatId, chat: opened } : {}));
        }
      } else if (o.regenerate) {
        patchChat(res.chatId, (c) => {
          if (!c) return c;
          const msgs = [...c.messages];
          while (msgs.length && msgs[msgs.length - 1].role === "assistant") msgs.pop();
          return { ...c, messages: msgs };
        });
      } else {
        patchChat(res.chatId, (c) => c && { ...c, messages: [...c.messages, res.userMessage] });
      }
      refreshChats("");
    } catch (e) {
      toast(errText(e));
    }
  };

  /** Send from the message box, or queue it while the AI is still answering.
   *  `only` sends just those files and leaves the box's own attachments be. */
  const send = (place: Item, text: string, only?: LibFile[]) => {
    const { chatId, pending, sheet, mode, newIn } = convs[place];
    const attachments = only ?? pending;
    const skills = only ? [] : convs[place].skills;
    // The text a suggestion filled in is sent now. Kept, it would come back
    // when the message box moves from the start screen to the chat.
    if (!only) patch(place, { pending: [], skills: [], prefill: undefined });
    if (chatId && live[chatId]) {
      const q: QueuedMessage = { id: `${Date.now()}-${Math.random()}`, text, attachments, web, sheet, mode, skills };
      setQueue((qs) => ({ ...qs, [chatId]: [...(qs[chatId] ?? []), q] }));
      return;
    }
    sendTo({ place, chatId, text, attachments, web, sheet, mode, skills, folder: chatId ? undefined : newIn ?? undefined });
  };

  /** Sends a picture the user drew on back to the chat it came from. */
  const sendMarkup = async (note: string, dataUrl: string) => {
    const place = markup && placeOf(markup.chatId);
    if (!place) return;
    const stamp = new Date().toLocaleTimeString().replace(/[: ]/g, "-");
    try {
      const file = await api.importData(`Marked-up screenshot ${stamp}.png`, dataUrl);
      send(place, note || "Look at what I marked on this screenshot.", [file]);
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
    sendTo({ place: placeOf(cid) ?? "", chatId: cid, mode: next.mode, text: next.text, attachments: next.attachments, web: next.web, sheet: next.sheet, skills: next.skills });
  };

  /** Sends a waiting message right away: it goes to the front of the line, and
   *  the answer being written stops, which lets the next one go. */
  const sendNow = (cid: string, id: string) => {
    setQueue((qs) => {
      const all = qs[cid] ?? [], first = all.find((q) => q.id === id);
      return first ? { ...qs, [cid]: [first, ...all.filter((q) => q !== first)] } : qs;
    });
    if (!live[cid]) { setTimeout(() => flushRef.current(cid)); return; }
    stopped.current.add(cid);
    api.stop(cid);
  };

  const openScheduler = (place: Item, prompt: string) => {
    const { chatId, chat, sheet, mode } = convs[place];
    setFocus(place);
    setEditor({ prompt, chatId, chatTitle: chat?.title, web, sheet, agent: mode.agent, modelId });
  };

  // A card starts a fresh idea: it replaces the text, the attachments and the
  // switches left over from whatever was picked before, so nothing carries
  // over from one card to the next.
  const pickSuggestion = (place: Item, s: Suggestion) => {
    if (s.code) {
      patch(place, { sheet: false });
      setMode(place, defaultMode("coding"));
      return;
    }
    if (!!s.web !== web) setWebSearch(!!s.web);
    patch(place, { sheet: !!s.sheet, pending: [], skills: [], draft: s.text, prefill: { text: s.text, n: Date.now() } });
  };

  const setWebSearch = (v: boolean) => {
    setWeb(v);
    api.setWebSearch(v);
  };

  const moveChat = (id: string, folderId: string) => {
    if ((chats.find((c) => c.id === id)?.folder ?? "") === folderId) return;
    // Move it straight away on screen; the list is reloaded to match the disk.
    setChats((cs) => cs.map((c) => (c.id === id ? { ...c, folder: folderId || undefined } : c)));
    api.moveChatToFolder(id, folderId).catch((e) => toast(errText(e))).finally(() => refreshChats());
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
  /** Makes this the model in use and loads it, so the next reply comes quickly. */
  const chooseModel = (id: string) => {
    setModelId(id);
    api.setDefaultModel(id).then((s) => { setSettings(s); refreshModels(); }).catch((e) => toast(errText(e)));
    api.prepareModel(id);
  };
  const composer = (place: Item, { chatId, chat, mode, draft, pending, sheet, prefill, skills: chosen }: Conv) => {
    const currentLive = chatId ? live[chatId] : undefined;
    return <Composer
      chatId={chatId}
      mode={mode}
      onMode={(next) => setMode(place, next)}
      goal={chatId ? goals[chatId] : undefined}
      projects={projects}
      onAdded={(f) => setProjects((ps) => (ps.some((x) => x.id === f.id) ? ps : [...ps, f]))}
      onRemoved={(id) => { setProjects((ps) => ps.filter((x) => x.id !== id)); refreshHistory(); }}
      settings={settings}
      onLoad={loadModel}
      progress={currentLive?.progress}
      compactions={chat?.compactions ?? 0}
      draft={draft}
      onDraft={(draft) => patch(place, { draft })}
      pending={pending}
      onRemovePending={(id) => patch(place, (c) => ({ pending: c.pending.filter((f) => f.id !== id) }))}
      onAddPending={(f) => patch(place, (c) => ({ pending: [...c.pending, ...f] }))}
      skills={skills.filter((k) => !k.off && !k.new && (!k.for || (k.for === "coding") === mode.coding))}
      chosen={chosen}
      onChoose={(skills) => patch(place, { skills })}
      onSkills={() => (own ? ownWindow.tellMain({ skills: true }) : setView("skills"))}
      onSend={(t) => send(place, t)}
      busy={!!currentLive}
      onStop={() => { if (chatId) { stopped.current.add(chatId); api.stop(chatId); } }}
      // Coding and the agent each have a switch of their own, on to begin with.
      web={mode.coding ? !settings.noCodingSearch : mode.agent ? !settings.noAgentSearch : web}
      onWeb={mode.coding ? (on) => saveSettings({ ...settings, noCodingSearch: !on })
        : mode.agent ? (on) => saveSettings({ ...settings, noAgentSearch: !on }) : setWebSearch}
      sheet={sheet}
      onSheet={(sheet) => patch(place, { sheet })}
      models={models}
      remote={remote}
      modelId={modelId}
      seesPictures={seesPictures}
      onModel={chooseModel}
      onManageModels={() => (own ? ownWindow.tellMain({ models: true }) : setView("models"))}
      onServices={() => (own ? ownWindow.tellMain({ services: true }) : openServices())}
      usage={{
        used: chatId ? usage[chatId]?.used ?? chat?.lastTokens ?? 0 : 0,
        max: away?.context || (engine.modelId === modelId && engine.nCtx) || settings.modelOptions?.[modelId]?.context || (chatId && usage[chatId]?.max) || chat?.lastLimit || 0,
      }}
      prefill={prefill}
      homeMode={!chat}
      dragging={dragging}
      adding={adding[place] ?? 0}
      onError={toast}
      queue={chatId ? queue[chatId] ?? [] : []}
      onRemoveQueued={(id) => chatId && setQueue((qs) => ({ ...qs, [chatId]: (qs[chatId] ?? []).filter((q) => q.id !== id) }))}
      onSendNow={(id) => chatId && sendNow(chatId, id)}
      onSchedule={(text) => openScheduler(place, text)}
    />;
  };
  const fileDrop = dragging && <div className="drop-overlay">Drop files to add them to your message</div>;
  /** What a place shows: its chat, or the start screen. */
  const conversation = (place: Item, c: Conv): ReactNode => {
    const { chat, chatId, mode } = c;
    if (chatId && !chat) return null; // on its way
    const body = chat ? <>
      <ChatView chat={chat} live={live[chat.id]} showThinking={settings.showThinking} focused={place === focus}
        onRedo={() => sendTo({ place, chatId, mode, text: "", attachments: [], web, sheet: c.sheet, regenerate: true })} onImage={(src) => setLightbox({ src, chat: chat.id })} onError={toast}
        onMarkup={(src, caption) => setMarkup({ src, caption, chatId: chat.id })}
        onWatch={chat.coding ? () => watch(chat.id) : undefined} />
      {composer(place, c)}
    </> : mode.coding ? (
      <div className="home fade-in coding-home">
        <ArtTitle />
        <p className="muted"></p>
        {composer(place, c)}
      </div>
    ) : mode.agent ? (
      <AgentHome mode={mode} onMode={(m) => setMode(place, m)} onPick={(text) => patch(place, { pending: [], skills: [], draft: text, prefill: { text, n: Date.now() } })}>{composer(place, c)}</AgentHome>
    ) : <Home onPick={(s) => pickSuggestion(place, s)}>{composer(place, c)}</Home>;
    return <><Runnable place={place} coding={mode.coding} onRun={askRun} ran={(chatId && ran[chatId]) || NONE}>{body}</Runnable>{fileDrop}</>;
  };
  // Uses a model file that is already on this computer.
  const addOwnModel = () => api.addCustomModel()
    .then((m) => {
      if (m) toast(m.pictureReader || m.speedUp
        ? `Now using “${m.title}”. On the Models page you can download files that ${m.pictureReader ? "let it see pictures" : ""}${m.pictureReader && m.speedUp ? " and " : ""}${m.speedUp ? "make it faster (its MTP file)" : ""}.`
        : `Now using “${m.title}”. You can switch models any time from the box where you type.`, "info");
    })
    .catch((e) => toast(errText(e)));

  // The tools are for the chat in use, or else for a coding chat beside it.
  const anyCoding = Object.values(convs).some((c) => c.mode.coding);
  const forAsked = asked && asked.from === `${focus} ${chatId}` ? asked : null;
  const toolConv = mode.coding ? cur : Object.values(convs).find((c) => c.mode.coding) ?? cur;
  const toolChat = forAsked?.chat || toolConv.chatId;

  let main: React.ReactElement | null = null;
  if (view === "scheduled") {
    main = <SchedulePage tasks={schedules} chats={chats}
      onNew={() => setEditor({ chatId: null, web, sheet: cur.sheet, modelId })}
      onEdit={(t) => setEditor({ task: t, chatTitle: chats.find((c) => c.id === t.chatId)?.title })}
      onOpenChat={openChat} onError={toast} />;
  } else if (view === "data") {
    main = <DataPage onError={toast} onDeleted={() => {
      // Forget everything about the old conversations, here as well as on disk.
      setConvs({ [FIRST]: blank() });
      setTree(startLayout(FIRST));
      setFocus(FIRST);
      setProjects([]);
      setHistory([]);
      setChats([]);
      setFolders([]);
      setLive({});
      setUsage({});
      setQueue({});
      setSchedules([]);
      setSkills([]);
      setGoals({});
      setView("data");
      api.getSettings().then((s) => { setSettings(s); }).catch(() => {});
      toast("Your data has been deleted.", "info");
    }} />;
  } else if (view === "skills") {
    main = <SkillsPage skills={skills} settings={settings} onSettings={saveSettings} onSkills={setSkills} onError={toast} />;
  } else if (view === "contacts") {
    main = <ContactsPage onError={toast} />;
  } else if (view === "library") {
    main = <LibraryPage onImage={(src) => setLightbox({ src })} onError={toast} />;
  } else if (view === "models") {
    main = <ModelsPage onLoad={setLoadId} models={models} hardware={boot.hardware} downloads={downloads} defaultId={settings.defaultModel}
      onDownload={download} onCancel={(id) => api.cancelDownload(id)}
      onDelete={(id) => api.deleteModel(id).catch((e) => toast(errText(e)))}
      onAddOwn={addOwnModel}
      onHelper={(id, role) => api.downloadHelper(id, role).catch((e) => toast(errText(e)))}
      onStrata={(id) => api.downloadStrata(id).catch((e) => toast(errText(e)))}
      onDefault={chooseModel} />;
  } else if (view === "settings") {
    main = <SettingsPage settings={settings} version={boot.version} platform={boot.platform} update={update} downloads={downloads} onSave={saveSettings} onError={toast} />;
  } else if (installed.length === 0) {
    main = <Welcome options={recommendation} hardware={boot.hardware} downloads={downloads}
      models={models} onDownload={download} onCancel={(id) => api.cancelDownload(id)} onSeeAll={() => setView("models")} onAddOwn={addOwnModel} onServices={openServices} />;
  }
  const places: ChatPlace[] = main || own ? [] : Object.entries(convs).map(([item, c]) => ({
    item, chat: c.chatId, title: c.chat?.title || "New chat", body: conversation(item, c),
  }));
  const several = Object.keys(convs).length > 1;
  const notify = (!settings.noUpdateCheck || update.state === "downloading") && showNotice(update, localStorage, Date.now());

  return (
    <UndoProvider entries={history} refresh={refreshHistory} toast={toast}>
    <div className="app">
      <TitleBar platform={boot.platform} mode={mode} onMode={(next) => {
        setView("chat");
        if (kindOf(next) === kindOf(mode)) return;
        if (chatId) newChat();
        patch(focus, { sheet: false });
        setMode(focus, defaultMode(kindOf(next)));
      }} onBack={own && (() => leave.current(true))} light={theme === "light"} onLight={(light) => saveSettings({ ...settings, theme: light ? "light" : "" })}
        // Side by side, each chat has its title above it.
        title={view === "chat" && chat && !several ? chat.title : ""} onToggleSidebar={() => setCollapsed((c) => !c)}
        tasks={view === "chat" ? latestTasks(chat, currentLive) : null} working={!!currentLive}
        // In coding mode the IDE button is always there: with folders chosen it
        // opens them, and with none it lists every project to pick from.
        editorProjects={view === "chat" && mode.coding
          ? (() => { const chosen = projects.filter((p) => mode.folders.includes(p.id)); return chosen.length ? chosen : projects; })()
          : undefined}
        idePicker={view === "chat" && mode.coding && !projects.some((p) => mode.folders.includes(p.id))}
        onError={toast}
        onProjectAdded={(f) => setProjects((ps) => (ps.some((x) => x.id === f.id) ? ps : [...ps, f]))}
        update={collapsed && notify ? update.version : undefined}
        watched={watched} controlled={!!settings.phoneControl} panel={panel} onPanel={view === "chat" && anyCoding ? () => setPanel((p) => !p) : undefined} />
      {own ? <main className="main" data-place={FIRST}>{conversation(FIRST, cur)}</main> : <div className={`shell ${collapsed ? "collapsed" : ""}`}>
        <Sidebar
          // Each mode lists only its own chats.
          view={view} chats={chats.filter((c) => kindOf(c) === kindOf(mode))} agent={mode.agent} goals={goals} activeChatId={chatId} busyChats={busyChats} engine={engine} models={models} away={away}
          notice={notify && <UpdateNotice update={update} progress={downloads["update"]} platform={boot.platform} onError={toast}
            onLater={() => { putOff(update, localStorage, Date.now()); setUpdate({ ...update }); }} />}
          onNewChat={() => newChat()} onOpenChat={openChat} onView={setView}
          onNewChatIn={(folderId) => newChat(focus, folderId)}
          newChatIn={view === "chat" && !chatId ? cur.newIn : null}
          onBeside={view === "chat" && work.current?.fits(focus) ? (id) => openBeside(id, focus, "right") : undefined}
          onOwnWindow={(id) => giveWindow(id)} inWindows={new Set(Object.values(windows))}
          onRename={(id, t) => api.renameChat(id, t).then(() => refreshChats())}
          onPin={(id, p) => api.pinChat(id, p).then(() => refreshChats()).catch((e) => toast(errText(e)))}
          onDelete={(id) => api.deleteChat(id).then(() => { const place = placeOf(id); if (place) closePlace(place); refreshChats(); })}
          onSearch={(q) => { setQuery(q); refreshChats(q); }}
          // Folders too: a folder made in one mode never shows in the other.
          folders={folders.filter((f) => kindOf(f) === kindOf(mode))}
          onNewFolder={(name) => api.createChatFolder(name, kindOf(mode)).then((f) => { refreshFolders(); return f; }).catch((e) => { toast(errText(e)); return undefined; })}
          onRenameFolder={(id, name) => api.renameChatFolder(id, name).then(refreshFolders).catch((e) => toast(errText(e)))}
          onDeleteFolder={(id) => api.deleteChatFolder(id).then(() => {
            for (const place of Object.keys(convs)) patch(place, (c) => ({ newIn: c.newIn === id ? null : c.newIn }));
            refreshFolders();
            refreshChats();
          }).catch((e) => toast(errText(e)))}
          onMoveChat={moveChat}
          scheduledCount={schedules.filter((t) => t.enabled).length} skillsWaiting={skills.filter((k) => k.new || k.draft).length}
        />
        <main className="main">
          {main}
          <Workspace ref={work} shown={!main} tree={tree} setTree={setTree} chats={places} focus={focus} onFocus={setFocus}
            tools={panel && (anyCoding || !!forAsked)} onTools={(on) => { setPanel(on); if (!on) setAsked(null); }}
            toolChat={toolChat} working={!!toolChat && !!live[toolChat]} projects={projects.filter((p) => toolConv.mode.folders.includes(p.id))}
            onRan={refreshRan} onError={toast} onCloseChat={closePlace} onDropChat={openBeside} onChatWindow={giveWindow} onFolder={moveChat} />
        </main>
      </div>}
      {runWhere && <Menu anchor={runWhere.at} onClose={() => setRunWhere(null)} align="right" width={230}>
        <div className="menu-title label">Run it in</div>
        {runWhere.projects.map((p) => <button key={p.id} title={p.path} onClick={() => runIn(p, runWhere.commands, runWhere.chat)}><IFolder size={16} /><span className="grow">{p.name}</span></button>)}
      </Menu>}
      <Toasts items={toasts} onDismiss={(id) => setToasts((t) => t.filter((x) => x.id !== id))} />
      {loadId && models.some((m) => m.installed && m.model.id === loadId) && <LoadOptions
        p={{ settings, models, modelId: loadId, onLoad: loadModel, busy: busyChats.size > 0, onError: toast }}
        close={() => setLoadId("")} />}
      {lightbox && <Lightbox src={lightbox.src} messages={lightbox.chat ? [...Object.values(convs).find((c) => c.chat?.id === lightbox.chat)?.chat?.messages ?? [], live[lightbox.chat]] : undefined}
        onOpen={(src) => setLightbox({ ...lightbox, src })} onClose={() => setLightbox(null)} />}
      {markup && placeOf(markup.chatId) && <Markup src={markup.src} caption={markup.caption} busy={!!live[markup.chatId]}
        onSend={sendMarkup} onClose={() => setMarkup(null)} onError={toast} />}
      {editor && (
        <ScheduleEditor init={editor} onClose={() => setEditor(null)} onSaved={(t) => {
          const fromBox = !editor.task && !!editor.prompt;
          setEditor(null);
          if (fromBox) patch(focus, { prefill: { text: "", n: Date.now() } });
          toast(`Scheduled for ${friendlyTime(new Date(t.next))}. You'll find it under Scheduled.`, "info");
        }} />
      )}
    </div>
    </UndoProvider>
  );
}

/** Gives the commands in a chat's replies their Run button, in coding mode. */
function Runnable({ place, coding, onRun, ran, children }: {
  place: Item; coding: boolean; onRun: (place: Item, commands: string[], at: HTMLElement) => void; ran: Record<string, number>; children: ReactNode;
}) {
  const runner = useMemo<Runner>(() => ({ run: (commands, at) => onRun(place, commands, at), ran }), [place, onRun, ran]);
  return <RunContext value={coding ? runner : null}>{children}</RunContext>;
}

// An app-wide message goes to the window the user is in.
const here = () => !separate || document.hasFocus();
