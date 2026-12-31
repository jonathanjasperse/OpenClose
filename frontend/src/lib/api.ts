// Thin, typed wrapper around the Go methods Wails exposes.
import * as Go from "../../wailsjs/go/main/App";
import * as Ed from "../../wailsjs/go/main/Editor";
import * as Win from "../../wailsjs/go/main/Window";
import * as RT from "../../wailsjs/runtime/runtime";
import type {
  AICommand, AIConnection, AIServices, AppDocs, BrowserScreen, Contact, Goal, Mode, ModeName, Project, HistoryEntry, UndoOutcome, Bootstrap, CatalogModel, Chat, ChatFolder, ChatSummary, DataUsage, EngineState, Grid, LibFile, Memories, ModelInfo, ModelOptions, ModelPlan, RemoteModel, ScheduledTask, ServiceDraft, Settings, Skill, SkillText, EditorInfo, FileView, ProjectTree, SaveResult, SearchResults, Site, TerminalOutput, ToMain, ToWindow, UpdateInfo, WindowInfo, WindowRequest,
} from "./types";

// A separate window has none of the app's own methods (see popout.go). It is
// given stand-ins that pass each call on to the main window's copy.
const bound = (globalThis as unknown as { go?: { main?: Record<string, unknown> } }).go?.main;
export const separate = !!bound?.Window && !bound.App;
if (separate) {
  bound!.App = new Proxy({}, { get: (_, name) => (...args: unknown[]) => Win.Call(String(name), JSON.stringify(args)) });
}

const cast = <T,>(p: Promise<unknown>) => p as Promise<T>;

export const api = {
  bootstrap: () => cast<Bootstrap>(Go.Bootstrap()),
  /** The newer version of OpenClose found so far. */
  update: () => cast<UpdateInfo>(Go.Update()),
  checkForUpdate: () => cast<UpdateInfo>(Go.CheckForUpdate()),
  downloadUpdate: () => Go.DownloadUpdate(),
  /** Opens the installer and closes OpenClose. */
  installUpdate: () => Go.InstallUpdate(),
  phoneStatus: () => Go.PhoneStatus(),
  pairPhone: () => Go.PairPhone(),
  forgetPhone: () => Go.ForgetPhone(),
  /** Where Drive on the phone keeps its files, and the room there. */
  driveStatus: () => Go.DriveStatus(),
  /** Opens a folder picker. Closing it changes nothing. */
  chooseDriveFolder: () => Go.ChooseDriveFolder(),
  /** Turns Drive off; the folder and its files stay. */
  forgetDriveFolder: () => Go.ForgetDriveFolder(),
  openDriveFolder: () => Go.OpenDriveFolder(),
  listModels: () => cast<ModelInfo[]>(Go.ListModels()),
  recommendation: () => cast<ModelInfo[]>(Go.Recommendation()),
  download: (id: string) => Go.DownloadModel(id),
  /** Downloads a helper file offered for a model file the user added:
   *  "vision" for its picture reader, "draft" for its MTP file. */
  downloadHelper: (id: string, role: "vision" | "draft") => Go.DownloadHelper(id, role),
  downloadStrata: (id: string) => Go.DownloadStrata(id),
  /** The tools for building Android apps and trying them on an emulator. */
  androidStatus: () => Go.AndroidStatus(),
  androidLicense: () => Go.AndroidLicense(),
  /** `license` is the text the user just accepted, or "" if they did before. */
  installAndroid: (license: string) => Go.InstallAndroid(license),
  removeAndroid: () => Go.RemoveAndroid(),
  cancelDownload: (id: string) => Go.CancelDownload(id),
  deleteModel: (id: string) => Go.DeleteModel(id),
  /** Opens a file picker; resolves to null if the user cancels. */
  addCustomModel: () => cast<CatalogModel | null>(Go.AddCustomModel()),
  /** The servers and services AI models can run on, and those the user added. */
  aiServices: () => cast<AIServices>(Go.AIServices()),
  remoteModels: () => cast<RemoteModel[]>(Go.RemoteModels()),
  /** Checks a server or service first, and keeps it only if it answers. */
  saveAIService: (d: ServiceDraft) => cast<AIConnection>(Go.SaveAIService(d as any)),
  showAIModels: (id: string, models: string[]) => Go.ShowAIModels(id, models),
  removeAIService: (id: string) => Go.RemoveAIService(id),
  setDefaultModel: (id: string) => cast<Settings>(Go.SetDefaultModel(id)),
  prepareModel: (id: string) => Go.PrepareModel(id),
  unloadModel: () => Go.UnloadModel(),
  planModel: (id: string, options: ModelOptions) => cast<ModelPlan>(Go.PlanModel(id, options as any)),
  engineState: () => cast<EngineState>(Go.EngineState()),

  listChats: (q = "") => cast<ChatSummary[]>(Go.ListChats(q)),
  getChat: (id: string) => cast<Chat>(Go.GetChat(id)),
  deleteChat: (id: string) => Go.DeleteChat(id),
  renameChat: (id: string, t: string) => Go.RenameChat(id, t),
  setChatEffort: (id: string, effort: string) => Go.SetChatEffort(id, effort),
  pinChat: (id: string, p: boolean) => Go.PinChat(id, p),
  chatFolders: () => cast<ChatFolder[] | null>(Go.ChatFolders()),
  /** Makes a folder for the chats of one mode. */
  createChatFolder: (name: string, mode: ModeName) => cast<ChatFolder>(Go.CreateChatFolder(name, mode)),
  renameChatFolder: (id: string, name: string) => Go.RenameChatFolder(id, name),
  /** Removes the folder; its chats are kept. */
  deleteChatFolder: (id: string) => Go.DeleteChatFolder(id),
  /** Files a chat in a folder, or takes it out when folderId is "". */
  moveChatToFolder: (chatId: string, folderId: string) => Go.MoveChatToFolder(chatId, folderId),
  projects: () => cast<Project[] | null>(Go.Projects()),
  /** Opens a folder picker; resolves to null if the user cancels. */
  addProject: () => cast<Project | null>(Go.AddProject()),
  openProject: (id: string) => Go.OpenProject(id),
  /** Opens the code editor window for a project, or brings it forward. */
  openEditor: (id: string) => Go.OpenEditor(id),
  /** Forgets a folder; the folder and its files are left where they are. */
  removeProject: (id: string) => Go.RemoveProject(id),
  resolveAction: (id: string, allow: boolean) => Go.ResolveAction(id, allow),
  changeHistory: () => cast<HistoryEntry[] | null>(Go.ChangeHistory()),
  undoChanges: (id: string, redo: boolean, all: boolean) => cast<UndoOutcome>(Go.UndoChanges(id, redo, all)),
  send: (req: Mode & {
    chatId: string; text: string; attachmentIds: string[]; webSearch: boolean;
    sheetMode: boolean; modelId: string; regenerate: boolean; skillIds?: string[];
  }) => cast<{ chatId: string; userMessage: any; assistantId: string; isNew: boolean }>(Go.Send(req as any)),
  /** Has the engine read a coding chat while the user types, so that the
   *  reply starts sooner. */
  readAhead: (chatId: string, modelId: string, mode: Mode) => Go.ReadAhead({ ...mode, chatId, modelId } as any),
  stop: (chatId: string) => Go.Stop(chatId),
  transcribePrompt: (id: string, samples: string) => Go.TranscribePrompt(id, samples),
  cancelDictation: (id: string) => Go.CancelDictation(id),

  pickFiles: () => cast<LibFile[] | null>(Go.PickFiles()),
  importFiles: (paths: string[]) => cast<LibFile[] | null>(Go.ImportFiles(paths)),
  importData: (name: string, dataUrl: string) => cast<LibFile>(Go.ImportData(name, dataUrl)),
  library: () => cast<LibFile[] | null>(Go.Library()),
  openFile: (id: string) => Go.OpenFile(id),
  revealFile: (id: string) => Go.RevealFile(id),
  saveFileAs: (id: string) => cast<string>(Go.SaveFileAs(id)),
  deleteFile: (id: string) => Go.DeleteFile(id),
  sheetPreview: (id: string) => cast<Grid[]>(Go.SheetPreview(id)),

  listSchedules: () => cast<ScheduledTask[] | null>(Go.ListSchedules()),
  saveSchedule: (t: Partial<ScheduledTask>) => cast<ScheduledTask>(Go.SaveSchedule(t as any)),
  deleteSchedule: (id: string) => Go.DeleteSchedule(id),
  setScheduleEnabled: (id: string, on: boolean) => Go.SetScheduleEnabled(id, on),
  runScheduleNow: (id: string) => Go.RunScheduleNow(id),

  getSettings: () => cast<Settings>(Go.GetSettings()),
  /** The tools the models use and the instructions written for them. */
  getDocs: () => cast<AppDocs>(Go.GetDocs()),
  saveSettings: (s: Settings) => cast<Settings>(Go.SaveSettings(s as any)),
  setWebSearch: (on: boolean) => Go.SetWebSearch(on),
  memories: () => cast<Memories>(Go.Memories()),
  addMemory: (coding: boolean, text: string) => cast<Memories>(Go.AddMemory(coding, text)),
  editMemory: (id: string, text: string) => cast<Memories>(Go.EditMemory(id, text)),
  forgetMemory: (id: string) => cast<Memories>(Go.ForgetMemory(id)),
  skills: () => cast<Skill[]>(Go.Skills()),
  /** Saves a skill the user wrote or changed; a new one has no id. */
  saveSkill: (id: string, name: string, when: string, text: string, use: string) => cast<Skill[]>(Go.SaveSkill(id, name, when, text, use)),
  switchSkill: (id: string, on: boolean) => cast<Skill[]>(Go.SwitchSkill(id, on)),
  deleteSkill: (id: string) => cast<Skill[]>(Go.DeleteSkill(id)),
  /** Accepts what the AI suggested, or turns it down. */
  answerSkill: (id: string, accept: boolean) => cast<Skill[]>(Go.AnswerSkill(id, accept)),
  /** Has the AI write or change a skill. Nothing is saved. */
  draftSkill: (name: string, when: string, text: string, wish: string) => cast<SkillText>(Go.DraftSkill(name, when, text, wish)),
  contacts: () => cast<Contact[] | null>(Go.Contacts()),
  /** Saves a contact; a new one has no id. */
  saveContact: (c: Omit<Contact, "created">) => cast<Contact[] | null>(Go.SaveContact(c as any)),
  deleteContact: (id: string) => cast<Contact[] | null>(Go.DeleteContact(id)),
  /** The address emails are sent from, or "". */
  gmail: () => Go.Gmail(),
  /** Checks an app password with Gmail and keeps it on this computer. */
  connectGmail: (address: string, password: string) => Go.ConnectGmail(address, password),
  disconnectGmail: () => Go.DisconnectGmail(),
  /** What agent chats were left on to do, by chat. */
  goals: () => cast<Record<string, Goal> | null>(Go.Goals()),
  pauseGoal: (chatId: string) => Go.PauseGoal(chatId),
  resumeGoal: (chatId: string) => Go.ResumeGoal(chatId),
  endGoal: (chatId: string) => Go.EndGoal(chatId),
  openDataFolder: () => Go.OpenDataFolder(),
  dataUsage: () => cast<DataUsage>(Go.DataUsage()),
  /** Permanently deletes chats, files, scheduled messages and logs. Models are kept. */
  deleteAllData: () => Go.DeleteAllData(),
  openURL: (u: string) => Go.OpenURL(u),

  /** Web apps running on this computer. known are addresses terminals printed. */
  localSites: (chatId: string, known: string[]) => cast<Site[] | null>(Go.LocalSites(chatId, known)),
  stopSite: (address: string) => cast<boolean>(Go.StopSite(address)),
  checkSite: (address: string) => cast<Site>(Go.CheckSite(address)),
  watchBrowser: (chatId: string, after: number) => cast<BrowserScreen>(Go.WatchBrowser(chatId, after)),
  /** What the AI ran in a chat, as far as it changed after change `after`. */
  watchCommands: (chatId: string, after: number) => cast<{ n: number; list: AICommand[] | null }>(Go.WatchCommands(chatId, after)),
  /** Runs commands from a reply in a terminal. False when a program is running there. */
  runInTerminal: (id: string, chatId: string, commands: string[]) => Go.RunInTerminal(id, chatId, commands),
  /** When the user last ran each command of a chat, in milliseconds. */
  ranCommands: (chatId: string) => cast<Record<string, number>>(Go.RanCommands(chatId)),
  openTerminal: (id: string, project: string, cols: number, rows: number) => Go.OpenTerminal(id, project, cols, rows),
  /** Makes reader, a name of the caller's own, the one that gets what the
   *  terminal prints. */
  attachTerminal: (id: string, reader: string) => Go.AttachTerminal(id, reader),
  /** Waits until the terminal prints something. */
  readTerminal: (id: string, reader: string) => cast<TerminalOutput>(Go.ReadTerminal(id, reader)),
  writeTerminal: (id: string, text: string) => Go.WriteTerminal(id, text),
  resizeTerminal: (id: string, cols: number, rows: number) => Go.ResizeTerminal(id, cols, rows),
  closeTerminal: (id: string) => Go.CloseTerminal(id),

  /** Gives a chat, a terminal or the browser its own window; resolves to its ID. */
  openWindow: (req: WindowRequest) => Go.OpenWindow(req as any),
  frontWindow: (id: string) => Go.FrontWindow(id),
  tellWindow: (id: string, message: ToWindow) => Go.TellWindow(id, JSON.stringify(message)),
};

/** What a separate window can do for itself. */
export const ownWindow = {
  info: () => cast<WindowInfo>(Win.WindowInfo()),
  /** Events from the app start after this. */
  ready: () => Win.WindowReady(),
  /** Tells the main window something and brings it forward. */
  tellMain: (message: ToMain) => Win.TellMain(JSON.stringify(message)),
  /** Closes the window and gives this back to the main one. */
  leave: (state: unknown) => Win.LeaveWindow(state ? JSON.stringify(state) : ""),
};

export const on = <T,>(name: string, cb: (data: T) => void) => RT.EventsOn(name, cb as any);
/** The code editor window's own methods. They work on its one project. */
export const editorApi = {
  info: () => cast<EditorInfo>(Ed.EditorInfo()),
  tree: () => cast<ProjectTree>(Ed.ProjectTree()),
  read: (path: string) => cast<FileView>(Ed.ReadProjectFile(path)),
  version: (path: string) => Ed.ProjectFileVersion(path),
  /** Writes nothing and says `changed` when the file changed on disk since `version`, unless `force`. */
  save: (path: string, text: string, version: string, force: boolean) => cast<SaveResult>(Ed.SaveProjectFile(path, text, version, force)),
  /** Finds lines holding the text in the project's text files, ignoring case. */
  search: (query: string) => cast<SearchResults>(Ed.SearchProject(query)),
  /** Makes a new empty file, or a folder, and gives its path. */
  create: (path: string, folder: boolean) => Ed.CreateProjectItem(path, folder),
  /** Opens a web link in the user's web browser. */
  openLink: (url: string) => Ed.OpenLink(url),
  /** Shows the file or folder in Explorer, Finder or the file manager. */
  reveal: (path: string) => Ed.RevealProjectFile(path),
  openExternal: (path: string) => Ed.OpenProjectFile(path),
  setUnsaved: (unsaved: boolean) => Ed.SetUnsaved(unsaved),
  /** Closes the window even with changes that aren't saved. */
  close: () => Ed.CloseEditor(),
  light: () => Ed.LightLook(),
};

export const clipboard = { read: () => RT.ClipboardGetText(), write: (s: string) => { void RT.ClipboardSetText(s); } };

export const win = {
  minimise: () => RT.WindowMinimise(),
  toggleMaximise: () => RT.WindowToggleMaximise(),
  quit: () => RT.Quit(),
  /** Has the window's frame, and what shows before a page is drawn, match. */
  look: (light: boolean) => {
    if (light) RT.WindowSetLightTheme(); else RT.WindowSetDarkTheme();
    const c = light ? 255 : 0; // --bg in app.css
    RT.WindowSetBackgroundColour(c, c, c, 255);
  },
};
export const onFileDrop = (cb: (paths: string[], x: number, y: number) => void) =>
  RT.OnFileDrop((x: number, y: number, paths: string[]) => cb(paths, x, y), false);
export const offFileDrop = () => RT.OnFileDropOff();

export function errText(e: unknown): string {
  if (!e) return "Something went wrong.";
  if (typeof e === "string") return e;
  if (e instanceof Error) return e.message;
  return String(e);
}
