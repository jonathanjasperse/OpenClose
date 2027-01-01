export type FileKind = "image" | "document" | "sheet" | "other";

export interface LibFile {
  id: string;
  name: string;
  path: string;
  kind: FileKind;
  mime?: string;
  size: number;
  created: string;
  chatId?: string;
  origin: "uploaded" | "created" | "found";
  preview?: string;
  sheets?: number;
  rows?: number;
  sourceId?: string;
}

export interface Source {
  n: number;
  title: string;
  url: string;
  site: string;
  snippet: string;
}

/** A folder on this computer the AI can work in. */
export interface Project { id: string; name: string; path: string }
/** A file or folder in a project, for the code editor's file list. `path`
 *  is inside the project, with / between folders. */
export interface TreeItem { path: string; dir?: boolean }
/** Everything the code editor lists; `more` means the project holds more. */
export interface ProjectTree { items: TreeItem[]; more: boolean }
/** A file as the code editor shows it. Text always ends lines in \n.
 *  `version` changes whenever the file does; it is empty when it can't be shown. */
export interface FileView {
  path: string;
  kind: "text" | "picture" | "binary" | "large";
  text?: string;
  picture?: string;
  size: number;
  version?: string;
}
/** `changed` means the file changed on disk since it was loaded, so nothing was written. */
export interface SaveResult { version: string; changed: boolean }
/** A line in a file that holds the editor's search text. `line` and `column` start at 1. */
export interface SearchHit { path: string; line: number; column: number; text: string }
/** What a search inside the project's files found. */
export interface SearchResults { hits: SearchHit[]; more: boolean }
export interface EditorInfo { id: string; name: string; platform: string }
export type Permission = "ask" | "read" | "yolo";
export type ModeName = "chat" | "coding" | "agent";
export interface Mode {
  coding: boolean;
  agent?: boolean;
  /** In agent mode: keep working by itself until the goal is reached. */
  goal?: boolean;
  folders: string[];
  permission: Permission;
  effort: string;
}
/** A file the AI created, edited or removed in a project folder. `diff` holds
 *  unified-diff hunks; `clipped` means it stops early (the counts don't). */
export interface Change { path: string; kind: "create" | "edit" | "delete" | "move"; from?: string; added: number; removed: number; diff?: string; clipped?: boolean; size?: number }
/** A screenshot the AI sent; `file` is its library file, served at /files/<file>. */
export interface Shot { file: string; name?: string; page?: string; caption?: string; width: number; height: number }
/** `at` is how many characters (Unicode code points) of the reply's text came
 *  before this action, so a screenshot sent while working shows there. */
export interface Action { change?: Change; changes?: Change[]; detail?: string; label: string; result: string; shot?: Shot; tool?: string; args?: string; at?: number }
/** One reply's changes to project folders, in the undo history. `state`
 *  says whether they are all in place, all undone, or some of each. */
export interface HistoryEntry {
  id: string; chat: string; title: string; time: string;
  state: "done" | "undone" | "partly";
  files: { project: string; path: string; kind: Change["kind"]; from?: string; undone: boolean }[];
}
/** What an undo or redo did. When `done` is false nothing changed: `also`
 *  more replies would have to change with it. `kept` lists files left alone
 *  because they changed since. */
export interface UndoOutcome { done: boolean; also?: number; kept?: string[] }
export interface Message {
  actions?: Action[];
  id: string;
  role: "user" | "assistant";
  content: string;
  thinking?: string;
  thinkingSec?: number;
  attachments?: LibFile[];
  files?: LibFile[];
  sources?: Source[];
  webSearch?: boolean;
  /** Older chats: the single search the app ran. */
  searchQuery?: string;
  /** What the AI searched for while answering this message. */
  searchQueries?: string[];
  stats?:{ tokens: number; tokensPerSec: number; seconds: number };
  error?: string;
  modelId?: string;
  created: string;
  compacted?: boolean;
  notice?: string;
  /** Names of the skills the user chose for this message, or this reply used. */
  skills?: string[];
  /** The app wrote it, to go on with a goal. */
  auto?: boolean;
}

/** What an agent chat was left on to do. */
export interface Goal {
  text: string;
  state: "working" | "waiting" | "asking" | "paused" | "done";
  /** When it looks again, while it waits. */
  next: string;
  /** Why it stopped. */
  note?: string;
}

/** Someone the agent knows. The first address is the one used. */
export interface Contact { id: string; name: string; emails: string[] | null; bio: string; auto?: boolean; created: string }

export interface Chat {
  coding?: boolean;
  agent?: boolean;
  folders?: string[];
  compactions?: number;
  lastLimit?: number;
  id: string;
  title: string;
  created: string;
  updated: string;
  pinned: boolean;
  modelId: string;
  messages: Message[];
  summary?: string;
  activeSheet?: string;
  sheetMode?: boolean;
  lastTokens?: number;
  /** How hard the AI thinks in this chat, once that was chosen. */
  effort?: string;
}

export interface ChatSummary {
  coding?: boolean;
  agent?: boolean;
  id: string;
  title: string;
  updated: string;
  pinned: boolean;
  preview: string;
  /** The chat folder it is filed in, if any. */
  folder?: string;
}

/** A folder the user files chats in. Each mode has its own folders. */
export interface ChatFolder {
  id: string;
  name: string;
  /** Holds Coding mode chats, and shows only in Coding mode. */
  coding?: boolean;
  /** The same for agent mode. */
  agent?: boolean;
  created: string;
}

/** Advanced settings saved for one model; 0 or nothing means Auto for each. */
export interface ModelOptions {
  context: number;
  keyBits: number;
  valueBits: number;
  /** Processor threads while writing, and while reading. */
  threads?: number;
  batchThreads?: number;
  /** Tokens read at a time. */
  batch?: number;
  /** Memory for prompts read earlier; -1 is none. */
  cacheMB?: number;
  gpu?: "" | "on" | "off";
  mtp?: "" | "off";
  /** Unload after this long without use; -1 is never. */
  idleMinutes?: number;
  engine?: "" | "llama" | "strata";
}

/** What a model runs with. Each setting has the same name as in ModelOptions. */
export interface Tuning {
  context: number;
  keyBits: number;
  valueBits: number;
  threads: number;
  batchThreads: number;
  batch: number;
  cacheMB: number;
  gpu: boolean;
  mtp: boolean;
  idleMinutes: number;
  /** About how many bytes it all takes, without the prompt cache. */
  memory: number;
  /** That is more than this computer can spare. */
  tight: boolean;
}

/** What a model would run with if some settings were saved for it. */
export interface ModelPlan {
  /** How far the context slider goes. */
  max: number;
  use: Tuning;
  /** What Auto picks for each setting, with the others as they are. */
  auto: Tuning;
  /** The computer's threads, graphics card (if any) with its memory, and memory. */
  threads: number;
  card: string;
  vram: number;
  ram: number;
  hasMTP: boolean;
  /** What the model runs with, and what Auto picks. */
  engine: "llama" | "strata";
  autoEngine: "llama" | "strata";
  /** Strata can run it here, so there is a choice. */
  strata: boolean;
  /** Auto leaves Strata out, because it couldn't start this model. */
  gaveUp: boolean;
}

/** What a skill says: instructions for one kind of task. */
export interface SkillText { name: string; when: string; text: string; auto?: boolean; saved: string }
export interface Skill extends SkillText {
  id: string;
  /** Used in only one of the two, or in both when missing. */
  for?: "chat" | "coding";
  off?: boolean;
  uses?: number;
  /** The AI suggests it; it isn't used until the user accepts it. */
  new?: boolean;
  /** A change the AI suggests. */
  draft?: SkillText;
  /** Versions before this one, newest first. */
  earlier?: SkillText[];
}

export interface Memory { id: string; text: string; auto?: boolean; created: string }
/** Chats and coding each have their own list. */
export interface Memories { chat: Memory[]; coding: Memory[] }

/** A page running on this computer. */
export interface Site { url: string; title: string; ai: boolean; refuses: boolean }
/** What the AI's browser shows. image is empty when it hasn't changed. */
export interface BrowserScreen { open: boolean; url: string; image: string; n: number }
export interface TerminalOutput {
  text: string; ended: boolean; code: number;
  /** Another window shows the terminal now. */
  moved: boolean;
}

/** What a window of its own shows (see popout.go). */
export type WindowKind = "chat" | "terminal" | "browser" | "commands";
export interface WindowRequest {
  kind: WindowKind;
  chat: string;
  title: string;
  /** The page's own note of what was on screen, as JSON. */
  state: string;
  /** It was dragged out, to x and y on the screen. */
  dropped: boolean; x: number; y: number;
}
export interface WindowInfo extends WindowRequest { platform: string }
/** A window closed. state is empty when there is nothing to take back. */
export interface WindowClosed { id: string; kind: WindowKind; chat: string; state: string }

/** A chat on its way between windows. */
export interface ChatState {
  chatId: string;
  mode?: Mode;
  sheet?: boolean;
  draft: string;
  pending: LibFile[];
  skills?: string[];
  queue: QueuedMessage[];
  live?: Live;
  usage?: { used: number; max: number };
  /** The user asked for it back, rather than just closing the window. */
  back?: boolean;
}
/** A terminal on its way between windows. The shell itself stays put. */
export interface TerminalState {
  id: string; name: string; project: string;
  /** What is on its screen, and how large that is. */
  text: string; cols: number; rows: number;
  /** The shell has ended. */
  over: boolean;
}
/** What a separate window tells the main one. */
export type ToMain =
  | { run: { commands: string[]; project: string; chat: string } }
  | { watch: string } | { page: string } | { printed: string } | { models: true } | { skills: true } | { services: true };
/** What the main window tells the browser's and the AI terminal's. */
export interface ToWindow { chatId?: string | null; working?: boolean; printed?: string[]; page?: string }

export interface Settings {
  /** The AI may not add to the chat memory by itself. */
  noAutoMemory?: boolean;
  /** The AI may not write or change skills by itself. */
  noAutoSkills?: boolean;
  /** The AI may not search the web while it codes. */
  noCodingSearch?: boolean;
  /** Steps a coding reply may take: 0 or missing is the standard limit, -1 is none. */
  codingSteps?: number;
  /** The AI may not search the web in agent mode. */
  noAgentSearch?: boolean;
  /** Stops the daily look for a newer version of OpenClose. */
  noUpdateCheck?: boolean;
  /** The agent may email people in the contacts without showing it first. */
  mailContacts?: boolean;
  /** "light", or empty for the dark look. */
  theme?: string;
  /** The paired phone may see this computer's screen. */
  phoneScreen?: boolean;
  /** It may click and type on it too. */
  phoneControl?: boolean;
  /** The paired phone may run commands from coding replies. */
  phoneCommands?: boolean;
  /** The paired phone may not open the web pages of projects. */
  noPhonePages?: boolean;
  sandboxImage?: string;
  /** Pages the AI tests may not load code libraries from the internet. */
  noWebLibraries?: boolean;
  /** Commands the AI runs may not download packages and tools. */
  noPackageDownloads?: boolean;
  /** The AI may load the audio plugins it builds in REAPER. Off unless turned on. */
  pluginTesting?: boolean;
  androidTesting?: boolean;
  /** The AI may use the user's own apps, each once they allow it in a chat. */
  appControl?: boolean;
  /** Chats may use AI models that run elsewhere. Off unless turned on. */
  remoteModels?: boolean;
  modelOptions?: Record<string, ModelOptions>;
  defaultModel: string;
  webSearch: boolean;
  name: string;
  aboutMe: string;
  searchUrl?: string;
  showThinking: boolean;
  /** Send normal questions with no built-in system prompt (spreadsheet mode keeps it). */
  systemPromptOff: boolean;
  onboardingDone: boolean;
}

export interface CatalogModel {
  id: string;
  title: string;
  realName: string;
  maker: string;
  description: string;
  tier: number;
  vision: boolean;
  thinks: boolean;
  license: string;
  /** What to know before using it, if its license isn't free for everyone. */
  terms?: string;
  /** What is downloaded: the model ("model", in pieces if it is big), its
   *  picture reader ("vision") and MTP file ("draft"), each from a
   *  Hugging Face repo. A model file the user added has no repo. */
  files: { role: string; repo: string; path: string; size: number }[];
  /** A model file the user added from their own computer. */
  custom?: boolean;
  /** Where that file is (custom models only). */
  path?: string;
  /** For a file the user added without them: the picture reader and the
   *  MTP file of the built-in model it is a version of, which OpenClose
   *  can download. */
  pictureReader?: HelperOffer;
  speedUp?: HelperOffer;
}

export interface ModelInfo {
  model: CatalogModel;
  size: number;
  installed: boolean;
  fits: boolean;
  speed: number;
  speedLabel: string;
  note: string;
  /** The pick for everyday chats, and the one for coding and research. */
  recommended: boolean;
  forCoding: boolean;
  usesGpu: boolean;
  enoughDisk: boolean;
  downloading: boolean;
  isDefault: boolean;
  /** Bytes to download for the faster engine, if it helps here and isn't installed. */
  strata?: number;
}

export interface GPU { name: string; vendor: string; vram: number; discrete: boolean; }

export interface Hardware {
  os: string;
  arch: string;
  cpuName: string;
  threads: number;
  ram: number;
  freeRam: number;
  gpus: GPU[] | null;
  unifiedMemory: boolean;
  memBandwidth: number;
  diskFree: number;
  summary: string;
}

export interface EngineState {
  status: "stopped" | "loading" | "ready" | "error";
  modelId: string;
  message?: string;
  /** A plain explanation when the cause of a failure is known. */
  hint?: string;
  nCtx: number;
  vision: boolean;
  /** The model that loads once the replies being written are done. */
  next?: string;
  /** "strata" when that runs the model instead of llama.cpp. */
  engine?: string;
}

export interface Bootstrap {
  version: string;
  platform: string;
  settings: Settings;
  chats: ChatSummary[];
  models: ModelInfo[];
  recommendation: ModelInfo[];
  hardware: Hardware;
  engine: EngineState;
  searchAvailable: boolean;
  dataDir: string;
  remote: RemoteModel[] | null;
}

/** A model that runs elsewhere, as the model menu shows it. */
export interface RemoteModel {
  id: string;
  name: string;
  /** The server or service. `own` says it is the user's own server. */
  where: string;
  own: boolean;
  context: number;
  vision: boolean;
}
/** A server or online service the user connected. Its key never comes here. */
export interface AIConnection {
  id: string;
  kind: string;
  name: string;
  address: string;
  hasKey: boolean;
  slots?: number;
  models: { id: string; name: string; context: number; vision?: boolean; noTools?: boolean; shown: boolean }[];
}
export interface AIServices {
  /** `typed` means the user types its address. */
  kinds: { kind: string; name: string; keyPage: string; typed: boolean }[];
  list: AIConnection[];
}
export interface ServiceDraft { id: string; kind: string; name: string; address: string; key: string; context: number }

/** A command the AI ran, for the side panel. */
export interface AICommand {
  id: number;
  /** The project and the folder in it. */
  where: string;
  text: string;
  output: string;
  state: "running" | "done" | "stopped" | "slow" | "closed";
  code: number;
  seconds: number;
}

export interface ChatEvent {
  action?: Action;
  change?: Change;
  detail?: string;
  requestId?: string;
  chatId: string;
  messageId: string;
  type: "approval" | "resolved" | "progress" | "usage" | "action" | "status" | "sources" | "thinking" | "content" | "done" | "error" | "title" | "compacted" | "drive" | "goal";
  /** With a goal event: how it stands now, or nothing when it ended. */
  goal?: Goal;
  text?: string;
  sources?: Source[];
  message?: Message;
  title?: string;
  used?: number;
  max?: number;
  /** With a status: what the AI is running. */
  command?: string;
}

/** A newer version of OpenClose. version is empty if there is none. */
export interface UpdateInfo {
  version: string;
  size: number;
  /** Says what is new. */
  page: string;
  state: "" | "available" | "downloading" | "ready";
}
export interface DownloadProgress {
  id: string;
  done: number;
  total: number;
  bytesPerSec: number;
  state: "downloading" | "done" | "error" | "canceled";
  error?: string;
  eta: number;
}

export interface Grid {
  name: string;
  rows: string[][];
  formulas: string[][];
  numRows: number;
  numCols: number;
}

/** A reply that is still being written. */
export interface Live {
  approval?: ChatEvent;
  progress?: number;
  actions?: Action[];
  chatId: string;
  assistantId: string;
  status: string;
  thinking: string;
  content: string;
  sources: Source[];
  /** What the AI is running now, which the side panel can show. */
  command?: string;
  thinkStart?: number;
  thinkEnd?: number;
  compacted?: string;
  /** When the message was sent, for the counter beside the working line. */
  started?: number;
}

export type Repeat = "once" | "daily" | "weekdays" | "weekly";

/** A prompt that OpenClose sends by itself at a chosen time. */
export interface ScheduledTask {
  id: string;
  title: string;
  prompt: string;
  chatId?: string;
  webSearch: boolean;
  sheetMode: boolean;
  /** Sent in agent mode. */
  agent?: boolean;
  modelId?: string;
  repeat: Repeat;
  next: string;
  enabled: boolean;
  created?: string;
  lastRun?: string;
  lastChatId?: string;
  lastError?: string;
}

/** A message written while the AI was still answering; sent when it finishes. */
export interface QueuedMessage {
  mode: Mode;
  id: string;
  text: string;
  attachments: LibFile[];
  web: boolean;
  sheet: boolean;
  /** IDs of the skills chosen for it. */
  skills?: string[];
}

/** What "Delete my data" would remove. */
export interface DataUsage {
  chats: number;
  files: number;
  bytes: number;
}

/** A helper file a model file the user added can download. */
export interface HelperOffer { file: { path: string; size: number }; from: string }

/** One thing a model can fill in when it calls a tool. */
export interface ArgDoc { name: string; type: string; desc: string; required: boolean }

/** A tool the models can use, explained for the Docs section in Settings.
 *  model and args are what the model reads, empty when this computer can't
 *  offer the tool. */
export interface ToolDoc { name: string; group: string; what: string; when: string; model: string; args: ArgDoc[] | null }

/** What the Docs section in Settings shows, read from the code that uses it. */
export interface AppDocs {
  chatTools: ToolDoc[];
  agentTools: ToolDoc[];
  codingTools: ToolDoc[];
  prompts: { chat: string; agent: string; sheets: string; finish: string; attachments: string };
  codingPrompt: string;
  promptOff: boolean;
  maxSearches: number;
  maxSteps: number;
  maxAgentSteps: number;
}
