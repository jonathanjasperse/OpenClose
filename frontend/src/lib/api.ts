// Thin, typed wrapper around the Go methods Wails exposes.
import * as Go from "../../wailsjs/go/main/App";
import * as Ed from "../../wailsjs/go/main/Editor";
import * as RT from "../../wailsjs/runtime/runtime";
import type {
  AICommand, AppDocs, BrowserScreen, Mode, Project, HistoryEntry, UndoOutcome, Bootstrap, CatalogModel, Chat, ChatFolder, ChatSummary, DataUsage, EngineState, Grid, LibFile, Memories, ModelInfo, ModelOptions, ModelPlan, ScheduledTask, Settings, EditorInfo, FileView, ProjectTree, SaveResult, SearchResults, Site, TerminalOutput,
} from "./types";

const cast = <T,>(p: Promise<unknown>) => p as Promise<T>;

export const api = {
  bootstrap: () => cast<Bootstrap>(Go.Bootstrap()),
  phoneStatus: () => Go.PhoneStatus(),
  pairPhone: () => Go.PairPhone(),
  forgetPhone: () => Go.ForgetPhone(),
  listModels: () => cast<ModelInfo[]>(Go.ListModels()),
  recommendation: () => cast<ModelInfo[]>(Go.Recommendation()),
  download: (id: string) => Go.DownloadModel(id),
  /** Downloads a helper file offered for a model file the user added:
   *  "vision" for its picture reader, "draft" for its MTP file. */
  downloadHelper: (id: string, role: "vision" | "draft") => Go.DownloadHelper(id, role),
  cancelDownload: (id: string) => Go.CancelDownload(id),
  deleteModel: (id: string) => Go.DeleteModel(id),
  /** Opens a file picker; resolves to null if the user cancels. */
  addCustomModel: () => cast<CatalogModel | null>(Go.AddCustomModel()),
  setDefaultModel: (id: string) => cast<Settings>(Go.SetDefaultModel(id)),
  prepareModel: (id: string) => Go.PrepareModel(id),
  unloadModel: () => Go.UnloadModel(),
  planModel: (id: string, options: ModelOptions) => cast<ModelPlan>(Go.PlanModel(id, options as any)),
  engineState: () => cast<EngineState>(Go.EngineState()),

  listChats: (q = "") => cast<ChatSummary[]>(Go.ListChats(q)),
  getChat: (id: string) => cast<Chat>(Go.GetChat(id)),
  deleteChat: (id: string) => Go.DeleteChat(id),
  renameChat: (id: string, t: string) => Go.RenameChat(id, t),
  pinChat: (id: string, p: boolean) => Go.PinChat(id, p),
  chatFolders: () => cast<ChatFolder[] | null>(Go.ChatFolders()),
  /** Makes a folder for Chat mode, or for Coding mode when coding is true. */
  createChatFolder: (name: string, coding: boolean) => cast<ChatFolder>(Go.CreateChatFolder(name, coding)),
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
    sheetMode: boolean; modelId: string; regenerate: boolean;
  }) => cast<{ chatId: string; userMessage: any; assistantId: string; isNew: boolean }>(Go.Send(req as any)),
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
  openDataFolder: () => Go.OpenDataFolder(),
  dataUsage: () => cast<DataUsage>(Go.DataUsage()),
  /** Permanently deletes chats, files, scheduled messages and logs. Models are kept. */
  deleteAllData: () => Go.DeleteAllData(),
  openURL: (u: string) => Go.OpenURL(u),

  /** Web apps running on this computer. known are addresses terminals printed. */
  localSites: (chatId: string, known: string[]) => cast<Site[] | null>(Go.LocalSites(chatId, known)),
  checkSite: (address: string) => cast<Site>(Go.CheckSite(address)),
  watchBrowser: (chatId: string, after: number) => cast<BrowserScreen>(Go.WatchBrowser(chatId, after)),
  /** What the AI ran in a chat, as far as it changed after change `after`. */
  watchCommands: (chatId: string, after: number) => cast<{ n: number; list: AICommand[] | null }>(Go.WatchCommands(chatId, after)),
  /** Runs commands from a reply in a terminal. False when a program is running there. */
  runInTerminal: (id: string, chatId: string, commands: string[]) => Go.RunInTerminal(id, chatId, commands),
  /** When the user last ran each command of a chat, in milliseconds. */
  ranCommands: (chatId: string) => cast<Record<string, number>>(Go.RanCommands(chatId)),
  openTerminal: (id: string, project: string, cols: number, rows: number) => Go.OpenTerminal(id, project, cols, rows),
  /** Waits until the terminal prints something. */
  readTerminal: (id: string) => cast<TerminalOutput>(Go.ReadTerminal(id)),
  writeTerminal: (id: string, text: string) => Go.WriteTerminal(id, text),
  resizeTerminal: (id: string, cols: number, rows: number) => Go.ResizeTerminal(id, cols, rows),
  closeTerminal: (id: string) => Go.CloseTerminal(id),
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
};

export const clipboard = { read: () => RT.ClipboardGetText(), write: (s: string) => { void RT.ClipboardSetText(s); } };

export const win = {
  minimise: () => RT.WindowMinimise(),
  toggleMaximise: () => RT.WindowToggleMaximise(),
  quit: () => RT.Quit(),
};
export const onFileDrop = (cb: (paths: string[]) => void) =>
  RT.OnFileDrop((_x: number, _y: number, paths: string[]) => cb(paths), false);
export const offFileDrop = () => RT.OnFileDropOff();

export function errText(e: unknown): string {
  if (!e) return "Something went wrong.";
  if (typeof e === "string") return e;
  if (e instanceof Error) return e.message;
  return String(e);
}
