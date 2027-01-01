export namespace catalog {
	
	export class File {
	    role: string;
	    repo: string;
	    path: string;
	    size: number;
	
	    static createFrom(source: any = {}) {
	        return new File(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.role = source["role"];
	        this.repo = source["repo"];
	        this.path = source["path"];
	        this.size = source["size"];
	    }
	}
	export class HelperOffer {
	    file: File;
	    from: string;
	
	    static createFrom(source: any = {}) {
	        return new HelperOffer(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.file = this.convertValues(source["file"], File);
	        this.from = source["from"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Model {
	    id: string;
	    title: string;
	    realName: string;
	    maker: string;
	    description: string;
	    tier: number;
	    vision: boolean;
	    thinks: boolean;
	    license: string;
	    terms?: string;
	    files: File[];
	    custom: boolean;
	    path?: string;
	    pictureReader?: HelperOffer;
	    speedUp?: HelperOffer;
	
	    static createFrom(source: any = {}) {
	        return new Model(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.realName = source["realName"];
	        this.maker = source["maker"];
	        this.description = source["description"];
	        this.tier = source["tier"];
	        this.vision = source["vision"];
	        this.thinks = source["thinks"];
	        this.license = source["license"];
	        this.terms = source["terms"];
	        this.files = this.convertValues(source["files"], File);
	        this.custom = source["custom"];
	        this.path = source["path"];
	        this.pictureReader = this.convertValues(source["pictureReader"], HelperOffer);
	        this.speedUp = this.convertValues(source["speedUp"], HelperOffer);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace chat {
	
	export class PromptParts {
	    chat: string;
	    agent: string;
	    sheets: string;
	    finish: string;
	    attachments: string;
	
	    static createFrom(source: any = {}) {
	        return new PromptParts(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.chat = source["chat"];
	        this.agent = source["agent"];
	        this.sheets = source["sheets"];
	        this.finish = source["finish"];
	        this.attachments = source["attachments"];
	    }
	}
	export class SendRequest {
	    coding: boolean;
	    agent: boolean;
	    goal: boolean;
	    folders: string[];
	    permission: string;
	    effort: string;
	    chatId: string;
	    text: string;
	    attachmentIds: string[];
	    webSearch: boolean;
	    sheetMode: boolean;
	    modelId: string;
	    regenerate: boolean;
	    skillIds?: string[];
	
	    static createFrom(source: any = {}) {
	        return new SendRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.coding = source["coding"];
	        this.agent = source["agent"];
	        this.goal = source["goal"];
	        this.folders = source["folders"];
	        this.permission = source["permission"];
	        this.effort = source["effort"];
	        this.chatId = source["chatId"];
	        this.text = source["text"];
	        this.attachmentIds = source["attachmentIds"];
	        this.webSearch = source["webSearch"];
	        this.sheetMode = source["sheetMode"];
	        this.modelId = source["modelId"];
	        this.regenerate = source["regenerate"];
	        this.skillIds = source["skillIds"];
	    }
	}
	export class SendResult {
	    chatId: string;
	    userMessage: store.Message;
	    assistantId: string;
	    isNew: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SendResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.chatId = source["chatId"];
	        this.userMessage = this.convertValues(source["userMessage"], store.Message);
	        this.assistantId = source["assistantId"];
	        this.isNew = source["isNew"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace coding {
	
	export class ArgDoc {
	    name: string;
	    type: string;
	    desc: string;
	    required: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ArgDoc(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.type = source["type"];
	        this.desc = source["desc"];
	        this.required = source["required"];
	    }
	}
	export class Command {
	    id: number;
	    where: string;
	    text: string;
	    output: string;
	    state: string;
	    code: number;
	    seconds: number;
	
	    static createFrom(source: any = {}) {
	        return new Command(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.where = source["where"];
	        this.text = source["text"];
	        this.output = source["output"];
	        this.state = source["state"];
	        this.code = source["code"];
	        this.seconds = source["seconds"];
	    }
	}
	export class Commands {
	    n: number;
	    list: Command[];
	
	    static createFrom(source: any = {}) {
	        return new Commands(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.n = source["n"];
	        this.list = this.convertValues(source["list"], Command);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class EntryFile {
	    project: string;
	    path: string;
	    kind: string;
	    from?: string;
	    undone: boolean;
	
	    static createFrom(source: any = {}) {
	        return new EntryFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.project = source["project"];
	        this.path = source["path"];
	        this.kind = source["kind"];
	        this.from = source["from"];
	        this.undone = source["undone"];
	    }
	}
	export class Entry {
	    id: string;
	    chat: string;
	    title: string;
	    // Go type: time
	    time: any;
	    state: string;
	    files: EntryFile[];
	
	    static createFrom(source: any = {}) {
	        return new Entry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.chat = source["chat"];
	        this.title = source["title"];
	        this.time = this.convertValues(source["time"], null);
	        this.state = source["state"];
	        this.files = this.convertValues(source["files"], EntryFile);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class FileView {
	    path: string;
	    kind: string;
	    text?: string;
	    picture?: string;
	    size: number;
	    version?: string;
	
	    static createFrom(source: any = {}) {
	        return new FileView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.kind = source["kind"];
	        this.text = source["text"];
	        this.picture = source["picture"];
	        this.size = source["size"];
	        this.version = source["version"];
	    }
	}
	export class Folder {
	    id: string;
	    name: string;
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new Folder(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.path = source["path"];
	    }
	}
	export class Outcome {
	    done: boolean;
	    also?: number;
	    kept?: string[];
	
	    static createFrom(source: any = {}) {
	        return new Outcome(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.done = source["done"];
	        this.also = source["also"];
	        this.kept = source["kept"];
	    }
	}
	export class Saved {
	    version: string;
	    changed: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Saved(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.changed = source["changed"];
	    }
	}
	export class Screen {
	    open: boolean;
	    url: string;
	    image: string;
	    n: number;
	
	    static createFrom(source: any = {}) {
	        return new Screen(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.open = source["open"];
	        this.url = source["url"];
	        this.image = source["image"];
	        this.n = source["n"];
	    }
	}
	export class SearchHit {
	    path: string;
	    line: number;
	    column: number;
	    text: string;
	
	    static createFrom(source: any = {}) {
	        return new SearchHit(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.line = source["line"];
	        this.column = source["column"];
	        this.text = source["text"];
	    }
	}
	export class SearchResults {
	    hits: SearchHit[];
	    more: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SearchResults(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.hits = this.convertValues(source["hits"], SearchHit);
	        this.more = source["more"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Site {
	    url: string;
	    title: string;
	    ai: boolean;
	    refuses: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Site(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.title = source["title"];
	        this.ai = source["ai"];
	        this.refuses = source["refuses"];
	    }
	}
	export class ToolDoc {
	    name: string;
	    group: string;
	    what: string;
	    when: string;
	    model: string;
	    args: ArgDoc[];
	
	    static createFrom(source: any = {}) {
	        return new ToolDoc(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.group = source["group"];
	        this.what = source["what"];
	        this.when = source["when"];
	        this.model = source["model"];
	        this.args = this.convertValues(source["args"], ArgDoc);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TreeItem {
	    path: string;
	    dir?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new TreeItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.dir = source["dir"];
	    }
	}
	export class Tree {
	    items: TreeItem[];
	    more: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Tree(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], TreeItem);
	        this.more = source["more"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace hardware {
	
	export class GPU {
	    name: string;
	    vendor: string;
	    vram: number;
	    discrete: boolean;
	
	    static createFrom(source: any = {}) {
	        return new GPU(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.vendor = source["vendor"];
	        this.vram = source["vram"];
	        this.discrete = source["discrete"];
	    }
	}
	export class Info {
	    os: string;
	    arch: string;
	    cpuName: string;
	    threads: number;
	    cores: number;
	    ram: number;
	    freeRam: number;
	    gpus: GPU[];
	    unifiedMemory: boolean;
	    memBandwidth: number;
	    memType: string;
	    diskFree: number;
	    summary: string;
	
	    static createFrom(source: any = {}) {
	        return new Info(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.os = source["os"];
	        this.arch = source["arch"];
	        this.cpuName = source["cpuName"];
	        this.threads = source["threads"];
	        this.cores = source["cores"];
	        this.ram = source["ram"];
	        this.freeRam = source["freeRam"];
	        this.gpus = this.convertValues(source["gpus"], GPU);
	        this.unifiedMemory = source["unifiedMemory"];
	        this.memBandwidth = source["memBandwidth"];
	        this.memType = source["memType"];
	        this.diskFree = source["diskFree"];
	        this.summary = source["summary"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace llama {
	
	export class State {
	    status: string;
	    modelId: string;
	    message?: string;
	    hint?: string;
	    nCtx: number;
	    vision: boolean;
	    next?: string;
	    engine?: string;
	
	    static createFrom(source: any = {}) {
	        return new State(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	        this.modelId = source["modelId"];
	        this.message = source["message"];
	        this.hint = source["hint"];
	        this.nCtx = source["nCtx"];
	        this.vision = source["vision"];
	        this.next = source["next"];
	        this.engine = source["engine"];
	    }
	}
	export class Tuning {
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
	    memory: number;
	    tight: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Tuning(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.context = source["context"];
	        this.keyBits = source["keyBits"];
	        this.valueBits = source["valueBits"];
	        this.threads = source["threads"];
	        this.batchThreads = source["batchThreads"];
	        this.batch = source["batch"];
	        this.cacheMB = source["cacheMB"];
	        this.gpu = source["gpu"];
	        this.mtp = source["mtp"];
	        this.idleMinutes = source["idleMinutes"];
	        this.memory = source["memory"];
	        this.tight = source["tight"];
	    }
	}

}

export namespace main {
	
	export class AIServices {
	    kinds: remote.Service[];
	    list: remote.Connection[];
	
	    static createFrom(source: any = {}) {
	        return new AIServices(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kinds = this.convertValues(source["kinds"], remote.Service);
	        this.list = this.convertValues(source["list"], remote.Connection);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class AndroidStatus {
	    supported: boolean;
	    ready: boolean;
	    download: number;
	    disk: number;
	    own: number;
	    studio: boolean;
	    accepted: boolean;
	    installing: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AndroidStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.supported = source["supported"];
	        this.ready = source["ready"];
	        this.download = source["download"];
	        this.disk = source["disk"];
	        this.own = source["own"];
	        this.studio = source["studio"];
	        this.accepted = source["accepted"];
	        this.installing = source["installing"];
	    }
	}
	export class AppDocs {
	    chatTools: coding.ToolDoc[];
	    agentTools: coding.ToolDoc[];
	    codingTools: coding.ToolDoc[];
	    prompts: chat.PromptParts;
	    codingPrompt: string;
	    promptOff: boolean;
	    maxSearches: number;
	    maxSteps: number;
	    maxAgentSteps: number;
	
	    static createFrom(source: any = {}) {
	        return new AppDocs(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.chatTools = this.convertValues(source["chatTools"], coding.ToolDoc);
	        this.agentTools = this.convertValues(source["agentTools"], coding.ToolDoc);
	        this.codingTools = this.convertValues(source["codingTools"], coding.ToolDoc);
	        this.prompts = this.convertValues(source["prompts"], chat.PromptParts);
	        this.codingPrompt = source["codingPrompt"];
	        this.promptOff = source["promptOff"];
	        this.maxSearches = source["maxSearches"];
	        this.maxSteps = source["maxSteps"];
	        this.maxAgentSteps = source["maxAgentSteps"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ModelInfo {
	    model: catalog.Model;
	    size: number;
	    installed: boolean;
	    fits: boolean;
	    speed: number;
	    speedLabel: string;
	    note: string;
	    recommended: boolean;
	    forCoding: boolean;
	    usesGpu: boolean;
	    enoughDisk: boolean;
	    downloading: boolean;
	    isDefault: boolean;
	    strata?: number;
	
	    static createFrom(source: any = {}) {
	        return new ModelInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.model = this.convertValues(source["model"], catalog.Model);
	        this.size = source["size"];
	        this.installed = source["installed"];
	        this.fits = source["fits"];
	        this.speed = source["speed"];
	        this.speedLabel = source["speedLabel"];
	        this.note = source["note"];
	        this.recommended = source["recommended"];
	        this.forCoding = source["forCoding"];
	        this.usesGpu = source["usesGpu"];
	        this.enoughDisk = source["enoughDisk"];
	        this.downloading = source["downloading"];
	        this.isDefault = source["isDefault"];
	        this.strata = source["strata"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Bootstrap {
	    version: string;
	    platform: string;
	    settings: store.Settings;
	    chats: store.ChatSummary[];
	    models: ModelInfo[];
	    recommendation: ModelInfo[];
	    hardware: hardware.Info;
	    engine: llama.State;
	    searchAvailable: boolean;
	    dataDir: string;
	    remote: remote.Choice[];
	
	    static createFrom(source: any = {}) {
	        return new Bootstrap(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.platform = source["platform"];
	        this.settings = this.convertValues(source["settings"], store.Settings);
	        this.chats = this.convertValues(source["chats"], store.ChatSummary);
	        this.models = this.convertValues(source["models"], ModelInfo);
	        this.recommendation = this.convertValues(source["recommendation"], ModelInfo);
	        this.hardware = this.convertValues(source["hardware"], hardware.Info);
	        this.engine = this.convertValues(source["engine"], llama.State);
	        this.searchAvailable = source["searchAvailable"];
	        this.dataDir = source["dataDir"];
	        this.remote = this.convertValues(source["remote"], remote.Choice);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DriveStatus {
	    folder: string;
	    free: number;
	    total: number;
	    missing: boolean;
	
	    static createFrom(source: any = {}) {
	        return new DriveStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.folder = source["folder"];
	        this.free = source["free"];
	        this.total = source["total"];
	        this.missing = source["missing"];
	    }
	}
	export class EditorInfo {
	    id: string;
	    name: string;
	    platform: string;
	
	    static createFrom(source: any = {}) {
	        return new EditorInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.platform = source["platform"];
	    }
	}
	
	export class ModelPlan {
	    max: number;
	    use: llama.Tuning;
	    auto: llama.Tuning;
	    threads: number;
	    card: string;
	    vram: number;
	    hasMTP: boolean;
	    ram: number;
	    engine: string;
	    autoEngine: string;
	    strata: boolean;
	    gaveUp: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ModelPlan(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.max = source["max"];
	        this.use = this.convertValues(source["use"], llama.Tuning);
	        this.auto = this.convertValues(source["auto"], llama.Tuning);
	        this.threads = source["threads"];
	        this.card = source["card"];
	        this.vram = source["vram"];
	        this.hasMTP = source["hasMTP"];
	        this.ram = source["ram"];
	        this.engine = source["engine"];
	        this.autoEngine = source["autoEngine"];
	        this.strata = source["strata"];
	        this.gaveUp = source["gaveUp"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class UpdateInfo {
	    version: string;
	    size: number;
	    page: string;
	    state: string;
	
	    static createFrom(source: any = {}) {
	        return new UpdateInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.size = source["size"];
	        this.page = source["page"];
	        this.state = source["state"];
	    }
	}
	export class WindowInfo {
	    kind: string;
	    chat: string;
	    title: string;
	    state: string;
	    dropped: boolean;
	    x: number;
	    y: number;
	    platform: string;
	
	    static createFrom(source: any = {}) {
	        return new WindowInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.chat = source["chat"];
	        this.title = source["title"];
	        this.state = source["state"];
	        this.dropped = source["dropped"];
	        this.x = source["x"];
	        this.y = source["y"];
	        this.platform = source["platform"];
	    }
	}
	export class WindowRequest {
	    kind: string;
	    chat: string;
	    title: string;
	    state: string;
	    dropped: boolean;
	    x: number;
	    y: number;
	
	    static createFrom(source: any = {}) {
	        return new WindowRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.chat = source["chat"];
	        this.title = source["title"];
	        this.state = source["state"];
	        this.dropped = source["dropped"];
	        this.x = source["x"];
	        this.y = source["y"];
	    }
	}

}

export namespace phone {
	
	export class Status {
	    address: string;
	    peer: string;
	    code: string;
	    online: boolean;
	    problem: string;
	
	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.address = source["address"];
	        this.peer = source["peer"];
	        this.code = source["code"];
	        this.online = source["online"];
	        this.problem = source["problem"];
	    }
	}

}

export namespace remote {
	
	export class Choice {
	    id: string;
	    name: string;
	    where: string;
	    own: boolean;
	    context: number;
	    vision: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Choice(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.where = source["where"];
	        this.own = source["own"];
	        this.context = source["context"];
	        this.vision = source["vision"];
	    }
	}
	export class Model {
	    id: string;
	    name: string;
	    context: number;
	    output?: number;
	    vision?: boolean;
	    noTools?: boolean;
	    shown: boolean;
	    efforts?: string[];
	    thinking?: string[];
	    engine?: string;
	
	    static createFrom(source: any = {}) {
	        return new Model(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.context = source["context"];
	        this.output = source["output"];
	        this.vision = source["vision"];
	        this.noTools = source["noTools"];
	        this.shown = source["shown"];
	        this.efforts = source["efforts"];
	        this.thinking = source["thinking"];
	        this.engine = source["engine"];
	    }
	}
	export class Connection {
	    id: string;
	    kind: string;
	    name: string;
	    address: string;
	    hasKey: boolean;
	    slots?: number;
	    models: Model[];
	
	    static createFrom(source: any = {}) {
	        return new Connection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.name = source["name"];
	        this.address = source["address"];
	        this.hasKey = source["hasKey"];
	        this.slots = source["slots"];
	        this.models = this.convertValues(source["models"], Model);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Draft {
	    id: string;
	    kind: string;
	    name: string;
	    address: string;
	    key: string;
	    context: number;
	
	    static createFrom(source: any = {}) {
	        return new Draft(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.name = source["name"];
	        this.address = source["address"];
	        this.key = source["key"];
	        this.context = source["context"];
	    }
	}
	
	export class Service {
	    kind: string;
	    name: string;
	    keyPage: string;
	    typed: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Service(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.name = source["name"];
	        this.keyPage = source["keyPage"];
	        this.typed = source["typed"];
	    }
	}

}

export namespace schedule {
	
	export class Task {
	    id: string;
	    title: string;
	    prompt: string;
	    chatId?: string;
	    webSearch: boolean;
	    sheetMode: boolean;
	    agent?: boolean;
	    modelId?: string;
	    repeat: string;
	    // Go type: time
	    next: any;
	    enabled: boolean;
	    // Go type: time
	    created: any;
	    // Go type: time
	    lastRun?: any;
	    lastChatId?: string;
	    lastError?: string;
	
	    static createFrom(source: any = {}) {
	        return new Task(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.prompt = source["prompt"];
	        this.chatId = source["chatId"];
	        this.webSearch = source["webSearch"];
	        this.sheetMode = source["sheetMode"];
	        this.agent = source["agent"];
	        this.modelId = source["modelId"];
	        this.repeat = source["repeat"];
	        this.next = this.convertValues(source["next"], null);
	        this.enabled = source["enabled"];
	        this.created = this.convertValues(source["created"], null);
	        this.lastRun = this.convertValues(source["lastRun"], null);
	        this.lastChatId = source["lastChatId"];
	        this.lastError = source["lastError"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace sheets {
	
	export class Grid {
	    name: string;
	    rows: string[][];
	    formulas: string[][];
	    numRows: number;
	    numCols: number;
	
	    static createFrom(source: any = {}) {
	        return new Grid(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.rows = source["rows"];
	        this.formulas = source["formulas"];
	        this.numRows = source["numRows"];
	        this.numCols = source["numCols"];
	    }
	}

}

export namespace store {
	
	export class Shot {
	    file: string;
	    caption?: string;
	    name?: string;
	    page?: string;
	    width: number;
	    height: number;
	
	    static createFrom(source: any = {}) {
	        return new Shot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.file = source["file"];
	        this.caption = source["caption"];
	        this.name = source["name"];
	        this.page = source["page"];
	        this.width = source["width"];
	        this.height = source["height"];
	    }
	}
	export class Change {
	    path: string;
	    kind: string;
	    from?: string;
	    added: number;
	    removed: number;
	    diff?: string;
	    clipped?: boolean;
	    size?: number;
	
	    static createFrom(source: any = {}) {
	        return new Change(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.kind = source["kind"];
	        this.from = source["from"];
	        this.added = source["added"];
	        this.removed = source["removed"];
	        this.diff = source["diff"];
	        this.clipped = source["clipped"];
	        this.size = source["size"];
	    }
	}
	export class Action {
	    change?: Change;
	    changes?: Change[];
	    detail?: string;
	    label: string;
	    result: string;
	    shot?: Shot;
	    tool?: string;
	    args?: string;
	    at?: number;
	
	    static createFrom(source: any = {}) {
	        return new Action(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.change = this.convertValues(source["change"], Change);
	        this.changes = this.convertValues(source["changes"], Change);
	        this.detail = source["detail"];
	        this.label = source["label"];
	        this.result = source["result"];
	        this.shot = this.convertValues(source["shot"], Shot);
	        this.tool = source["tool"];
	        this.args = source["args"];
	        this.at = source["at"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class Stats {
	    tokens: number;
	    tokensPerSec: number;
	    seconds: number;
	
	    static createFrom(source: any = {}) {
	        return new Stats(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tokens = source["tokens"];
	        this.tokensPerSec = source["tokensPerSec"];
	        this.seconds = source["seconds"];
	    }
	}
	export class Source {
	    n: number;
	    title: string;
	    url: string;
	    site: string;
	    snippet: string;
	
	    static createFrom(source: any = {}) {
	        return new Source(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.n = source["n"];
	        this.title = source["title"];
	        this.url = source["url"];
	        this.site = source["site"];
	        this.snippet = source["snippet"];
	    }
	}
	export class File {
	    id: string;
	    name: string;
	    path: string;
	    kind: string;
	    mime: string;
	    size: number;
	    // Go type: time
	    created: any;
	    chatId?: string;
	    origin: string;
	    preview?: string;
	    sheets?: number;
	    rows?: number;
	    sourceId?: string;
	
	    static createFrom(source: any = {}) {
	        return new File(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.path = source["path"];
	        this.kind = source["kind"];
	        this.mime = source["mime"];
	        this.size = source["size"];
	        this.created = this.convertValues(source["created"], null);
	        this.chatId = source["chatId"];
	        this.origin = source["origin"];
	        this.preview = source["preview"];
	        this.sheets = source["sheets"];
	        this.rows = source["rows"];
	        this.sourceId = source["sourceId"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Message {
	    actions?: Action[];
	    id: string;
	    role: string;
	    content: string;
	    thinking?: string;
	    thinkingSec?: number;
	    attachments?: File[];
	    files?: File[];
	    sources?: Source[];
	    webSearch?: boolean;
	    searchQuery?: string;
	    searchQueries?: string[];
	    stats?: Stats;
	    error?: string;
	    modelId?: string;
	    // Go type: time
	    created: any;
	    compacted?: boolean;
	    notice?: string;
	    skills?: string[];
	    auto?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Message(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.actions = this.convertValues(source["actions"], Action);
	        this.id = source["id"];
	        this.role = source["role"];
	        this.content = source["content"];
	        this.thinking = source["thinking"];
	        this.thinkingSec = source["thinkingSec"];
	        this.attachments = this.convertValues(source["attachments"], File);
	        this.files = this.convertValues(source["files"], File);
	        this.sources = this.convertValues(source["sources"], Source);
	        this.webSearch = source["webSearch"];
	        this.searchQuery = source["searchQuery"];
	        this.searchQueries = source["searchQueries"];
	        this.stats = this.convertValues(source["stats"], Stats);
	        this.error = source["error"];
	        this.modelId = source["modelId"];
	        this.created = this.convertValues(source["created"], null);
	        this.compacted = source["compacted"];
	        this.notice = source["notice"];
	        this.skills = source["skills"];
	        this.auto = source["auto"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Chat {
	    coding?: boolean;
	    agent?: boolean;
	    folders?: string[];
	    compactions?: number;
	    lastLimit?: number;
	    id: string;
	    title: string;
	    // Go type: time
	    created: any;
	    // Go type: time
	    updated: any;
	    pinned: boolean;
	    modelId: string;
	    messages: Message[];
	    summary?: string;
	    activeSheet?: string;
	    sheetMode?: boolean;
	    lastTokens?: number;
	    memoryIds: string[];
	    skillList?: string;
	    skillsAt?: string;
	    skillsSum?: string;
	    day?: string;
	    dayAt?: string;
	    dayTold?: string;
	    canSearch?: boolean;
	    effort?: string;
	
	    static createFrom(source: any = {}) {
	        return new Chat(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.coding = source["coding"];
	        this.agent = source["agent"];
	        this.folders = source["folders"];
	        this.compactions = source["compactions"];
	        this.lastLimit = source["lastLimit"];
	        this.id = source["id"];
	        this.title = source["title"];
	        this.created = this.convertValues(source["created"], null);
	        this.updated = this.convertValues(source["updated"], null);
	        this.pinned = source["pinned"];
	        this.modelId = source["modelId"];
	        this.messages = this.convertValues(source["messages"], Message);
	        this.summary = source["summary"];
	        this.activeSheet = source["activeSheet"];
	        this.sheetMode = source["sheetMode"];
	        this.lastTokens = source["lastTokens"];
	        this.memoryIds = source["memoryIds"];
	        this.skillList = source["skillList"];
	        this.skillsAt = source["skillsAt"];
	        this.skillsSum = source["skillsSum"];
	        this.day = source["day"];
	        this.dayAt = source["dayAt"];
	        this.dayTold = source["dayTold"];
	        this.canSearch = source["canSearch"];
	        this.effort = source["effort"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ChatFolder {
	    id: string;
	    name: string;
	    coding?: boolean;
	    agent?: boolean;
	    // Go type: time
	    created: any;
	
	    static createFrom(source: any = {}) {
	        return new ChatFolder(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.coding = source["coding"];
	        this.agent = source["agent"];
	        this.created = this.convertValues(source["created"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ChatSummary {
	    coding?: boolean;
	    agent?: boolean;
	    id: string;
	    title: string;
	    // Go type: time
	    updated: any;
	    pinned: boolean;
	    preview: string;
	    folder?: string;
	    effort?: string;
	
	    static createFrom(source: any = {}) {
	        return new ChatSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.coding = source["coding"];
	        this.agent = source["agent"];
	        this.id = source["id"];
	        this.title = source["title"];
	        this.updated = this.convertValues(source["updated"], null);
	        this.pinned = source["pinned"];
	        this.preview = source["preview"];
	        this.folder = source["folder"];
	        this.effort = source["effort"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Contact {
	    id: string;
	    name: string;
	    emails: string[];
	    bio: string;
	    auto?: boolean;
	    // Go type: time
	    created: any;
	
	    static createFrom(source: any = {}) {
	        return new Contact(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.emails = source["emails"];
	        this.bio = source["bio"];
	        this.auto = source["auto"];
	        this.created = this.convertValues(source["created"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class Memory {
	    id: string;
	    text: string;
	    auto?: boolean;
	    // Go type: time
	    created: any;
	
	    static createFrom(source: any = {}) {
	        return new Memory(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.text = source["text"];
	        this.auto = source["auto"];
	        this.created = this.convertValues(source["created"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Memories {
	    chat: Memory[];
	    coding: Memory[];
	
	    static createFrom(source: any = {}) {
	        return new Memories(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.chat = this.convertValues(source["chat"], Memory);
	        this.coding = this.convertValues(source["coding"], Memory);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class ModelOptions {
	    context: number;
	    keyBits: number;
	    valueBits: number;
	    threads?: number;
	    batchThreads?: number;
	    batch?: number;
	    cacheMB?: number;
	    gpu?: string;
	    mtp?: string;
	    idleMinutes?: number;
	    engine?: string;
	    cacheBits?: number;
	
	    static createFrom(source: any = {}) {
	        return new ModelOptions(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.context = source["context"];
	        this.keyBits = source["keyBits"];
	        this.valueBits = source["valueBits"];
	        this.threads = source["threads"];
	        this.batchThreads = source["batchThreads"];
	        this.batch = source["batch"];
	        this.cacheMB = source["cacheMB"];
	        this.gpu = source["gpu"];
	        this.mtp = source["mtp"];
	        this.idleMinutes = source["idleMinutes"];
	        this.engine = source["engine"];
	        this.cacheBits = source["cacheBits"];
	    }
	}
	export class Settings {
	    modelOptions?: Record<string, ModelOptions>;
	    memories?: string[];
	    sandboxImage?: string;
	    noWebLibraries?: boolean;
	    defaultModel: string;
	    webSearch: boolean;
	    name: string;
	    aboutMe: string;
	    searchUrl?: string;
	    showThinking: boolean;
	    systemPromptOff: boolean;
	    onboardingDone: boolean;
	    noPackageDownloads?: boolean;
	    pluginTesting?: boolean;
	    androidTesting?: boolean;
	    appControl?: boolean;
	    remoteModels?: boolean;
	    noAutoMemory?: boolean;
	    noAutoSkills?: boolean;
	    noCodingSearch?: boolean;
	    codingSteps?: number;
	    noAgentSearch?: boolean;
	    mailContacts?: boolean;
	    theme?: string;
	    phoneScreen?: boolean;
	    phoneControl?: boolean;
	    phoneCommands?: boolean;
	    noPhonePages?: boolean;
	    noUpdateCheck?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.modelOptions = this.convertValues(source["modelOptions"], ModelOptions, true);
	        this.memories = source["memories"];
	        this.sandboxImage = source["sandboxImage"];
	        this.noWebLibraries = source["noWebLibraries"];
	        this.defaultModel = source["defaultModel"];
	        this.webSearch = source["webSearch"];
	        this.name = source["name"];
	        this.aboutMe = source["aboutMe"];
	        this.searchUrl = source["searchUrl"];
	        this.showThinking = source["showThinking"];
	        this.systemPromptOff = source["systemPromptOff"];
	        this.onboardingDone = source["onboardingDone"];
	        this.noPackageDownloads = source["noPackageDownloads"];
	        this.pluginTesting = source["pluginTesting"];
	        this.androidTesting = source["androidTesting"];
	        this.appControl = source["appControl"];
	        this.remoteModels = source["remoteModels"];
	        this.noAutoMemory = source["noAutoMemory"];
	        this.noAutoSkills = source["noAutoSkills"];
	        this.noCodingSearch = source["noCodingSearch"];
	        this.codingSteps = source["codingSteps"];
	        this.noAgentSearch = source["noAgentSearch"];
	        this.mailContacts = source["mailContacts"];
	        this.theme = source["theme"];
	        this.phoneScreen = source["phoneScreen"];
	        this.phoneControl = source["phoneControl"];
	        this.phoneCommands = source["phoneCommands"];
	        this.noPhonePages = source["noPhonePages"];
	        this.noUpdateCheck = source["noUpdateCheck"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class SkillText {
	    name: string;
	    when: string;
	    text: string;
	    auto?: boolean;
	    // Go type: time
	    saved: any;
	
	    static createFrom(source: any = {}) {
	        return new SkillText(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.when = source["when"];
	        this.text = source["text"];
	        this.auto = source["auto"];
	        this.saved = this.convertValues(source["saved"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Skill {
	    id: string;
	    name: string;
	    when: string;
	    text: string;
	    auto?: boolean;
	    // Go type: time
	    saved: any;
	    for?: string;
	    off?: boolean;
	    // Go type: time
	    created: any;
	    uses?: number;
	    new?: boolean;
	    draft?: SkillText;
	    earlier?: SkillText[];
	
	    static createFrom(source: any = {}) {
	        return new Skill(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.when = source["when"];
	        this.text = source["text"];
	        this.auto = source["auto"];
	        this.saved = this.convertValues(source["saved"], null);
	        this.for = source["for"];
	        this.off = source["off"];
	        this.created = this.convertValues(source["created"], null);
	        this.uses = source["uses"];
	        this.new = source["new"];
	        this.draft = this.convertValues(source["draft"], SkillText);
	        this.earlier = this.convertValues(source["earlier"], SkillText);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	export class Usage {
	    chats: number;
	    files: number;
	    bytes: number;
	
	    static createFrom(source: any = {}) {
	        return new Usage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.chats = source["chats"];
	        this.files = source["files"];
	        this.bytes = source["bytes"];
	    }
	}

}

export namespace terminal {
	
	export class Output {
	    text: string;
	    ended: boolean;
	    code: number;
	    moved: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Output(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.text = source["text"];
	        this.ended = source["ended"];
	        this.code = source["code"];
	        this.moved = source["moved"];
	    }
	}

}

