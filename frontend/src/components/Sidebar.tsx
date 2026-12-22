import { useEffect, useRef, useState, type DragEvent } from "react";
import type { ChatFolder, ChatSummary, EngineState, ModelInfo } from "../lib/types";
import { ICheck, IChevron, IChip, IClock, IClose, IEdit, IFolder, ILibrary, IMore, INew, IPin, IPlus, ISearch, ISettings, ITrash } from "./Icons";
import { Confirm, Menu } from "./Popover";

export type View = "chat" | "library" | "models" | "settings" | "scheduled" | "data";

export function Sidebar({
  view, chats, folders, activeChatId, busyChats, engine, models,
  onNewChat, onOpenChat, onView, onRename, onPin, onDelete, onSearch, scheduledCount = 0,
  onNewFolder, onRenameFolder, onDeleteFolder, onMoveChat, onNewChatIn, newChatIn,
}: {
  folders: ChatFolder[];
  /** Starts a new chat that is filed in this folder once it is sent. */
  onNewChatIn: (folderId: string) => void;
  /** The folder the new chat on screen will go in, if it was started from one. */
  newChatIn: string | null;
  /** Makes a folder and resolves to it. */
  onNewFolder: (name: string) => Promise<ChatFolder | undefined>;
  onRenameFolder: (id: string, name: string) => void;
  onDeleteFolder: (id: string) => void;
  /** Files a chat in a folder, or takes it out when folderId is "". */
  onMoveChat: (chatId: string, folderId: string) => void;
  scheduledCount?: number;
  view: View;
  chats: ChatSummary[];
  activeChatId: string | null;
  busyChats: Set<string>;
  engine: EngineState;
  models: ModelInfo[];
  onNewChat: () => void;
  onOpenChat: (id: string) => void;
  onView: (v: View) => void;
  onRename: (id: string, title: string) => void;
  onPin: (id: string, pinned: boolean) => void;
  onDelete: (id: string) => void;
  onSearch: (q: string) => void;
}) {
  const [searching, setSearching] = useState(false);
  const [query, setQuery] = useState("");
  /** The chat whose menu is open: anchored to its ··· button, or opened at
   *  `at` (the cursor) by a right-click. */
  const [menu, setMenu] = useState<{ id: string; el: HTMLElement; at?: { x: number; y: number } } | null>(null);
  const [renaming, setRenaming] = useState<string | null>(null);
  const [confirm, setConfirm] = useState<ChatSummary | null>(null);
  const [folderMenu, setFolderMenu] = useState<{ id: string; el: HTMLElement; at?: { x: number; y: number } } | null>(null);
  const [renamingFolder, setRenamingFolder] = useState<string | null>(null);
  const [confirmFolder, setConfirmFolder] = useState<ChatFolder | null>(null);
  const [dropOn, setDropOn] = useState<string | null>(null); // folder ID, or "" for out of folders
  // Which folders are open is remembered between visits.
  const [open, setOpen] = useState<Set<string>>(() => {
    try { return new Set(JSON.parse(localStorage.getItem("openFolders") || "[]")); } catch { return new Set(); }
  });
  const searchRef = useRef<HTMLInputElement>(null);

  const setFolderOpen = (id: string, on: boolean) => setOpen((prev) => {
    if (prev.has(id) === on) return prev;
    const next = new Set(prev);
    if (on) next.add(id); else next.delete(id);
    localStorage.setItem("openFolders", JSON.stringify([...next]));
    return next;
  });

  // The chat being looked at is never hidden inside a closed folder.
  const activeFolder = chats.find((c) => c.id === activeChatId)?.folder;
  useEffect(() => {
    if (activeFolder) setFolderOpen(activeFolder, true);
  }, [activeChatId, activeFolder]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    const t = setTimeout(() => onSearch(query), 180);
    return () => clearTimeout(t);
  }, [query]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (searching) searchRef.current?.focus();
  }, [searching]);

  const closeSearch = () => { setSearching(false); setQuery(""); };
  const menuChat = chats.find((c) => c.id === menu?.id);
  const modelTitle = models.find((m) => m.model.id === engine.modelId)?.model.title;
  // Pinned chats sit under their own heading. Search results stay one flat
  // list, since every match is worth seeing while someone is looking for it.
  // Chats filed in a folder sit inside it rather than under Pinned or Recents.
  const known = new Set(folders.map((f) => f.id));
  const filed = (c: ChatSummary) => !query && !!c.folder && known.has(c.folder);
  const pinned = query ? [] : chats.filter((c) => c.pinned && !filed(c));
  const recent = query ? chats : chats.filter((c) => !c.pinned && !filed(c));
  const firstLabel = query ? "Results" : folders.length > 0 ? "Folders" : pinned.length > 0 ? "Pinned" : "Recents";
  const menuFolder = folders.find((f) => f.id === folderMenu?.id);

  const newFolder = async (chatId?: string) => {
    const f = await onNewFolder("New folder");
    if (!f) return;
    if (chatId) onMoveChat(chatId, f.id);
    setFolderOpen(f.id, true);
    setRenamingFolder(f.id);
  };

  // Chats can be dragged onto a folder, or out of one onto the rest of the list.
  const dragType = "application/x-openclose-chat";
  const dropProps = (folderId: string) => ({
    onDragOver: (e: DragEvent) => {
      if (!e.dataTransfer.types.includes(dragType)) return;
      e.preventDefault();
      e.stopPropagation();
      e.dataTransfer.dropEffect = "move";
      setDropOn(folderId);
    },
    onDrop: (e: DragEvent) => {
      const id = e.dataTransfer.getData(dragType);
      setDropOn(null);
      if (!id) return;
      e.preventDefault();
      e.stopPropagation();
      if (chats.find((c) => c.id === id)?.folder === folderId) return;
      onMoveChat(id, folderId);
      if (folderId) setFolderOpen(folderId, true);
    },
  });

  const chatRow = (c: ChatSummary) => (
    <div
      key={c.id}
      className={`chat-item ${view === "chat" && activeChatId === c.id ? "active" : ""}`}
      onClick={() => renaming !== c.id && onOpenChat(c.id)}
      title={c.preview}
      draggable={!query && renaming !== c.id}
      onDragStart={(e) => { e.dataTransfer.setData(dragType, c.id); e.dataTransfer.effectAllowed = "move"; }}
      onDragEnd={() => setDropOn(null)}
      // Right-clicking a chat opens the same menu the ··· button does, at the cursor.
      onContextMenu={renaming === c.id ? undefined : (e) => {
        e.preventDefault();
        setFolderMenu(null);
        setMenu({ id: c.id, el: e.currentTarget, at: { x: e.clientX, y: e.clientY } });
      }}
    >
      {c.coding && <span className="pin" title="Coding" aria-label="Coding">&lt;/&gt;</span>}
      {renaming === c.id ? (
        <input
          className="rename-input"
          defaultValue={c.title}
          autoFocus
          onClick={(e) => e.stopPropagation()}
          onFocus={(e) => e.currentTarget.select()}
          onBlur={(e) => { onRename(c.id, e.currentTarget.value); setRenaming(null); }}
          onKeyDown={(e) => {
            if (e.key === "Enter") e.currentTarget.blur();
            if (e.key === "Escape") setRenaming(null);
          }}
        />
      ) : (
        <span className="t">{c.title || "New chat"}</span>
      )}
      {busyChats.has(c.id) && <span className="busy-dot" title="Writing a reply…" />}
      <button
        className={`pin-btn ${c.pinned ? "on" : ""}`}
        aria-label={c.pinned ? "Unpin chat" : "Pin chat to the top"}
        aria-pressed={c.pinned}
        title={c.pinned ? "Unpin" : "Pin to top"}
        onClick={(e) => { e.stopPropagation(); onPin(c.id, !c.pinned); }}
      >
        <IPin size={14} />
      </button>
      <button
        className={`more ${menu?.id === c.id ? "open" : ""}`}
        aria-label="Chat options"
        onClick={(e) => { e.stopPropagation(); setMenu(menu?.id === c.id ? null : { id: c.id, el: e.currentTarget }); }}
      >
        <IMore />
      </button>
    </div>
  );

  // The folder row, shared by the click and the right-click so both open the
  // same menu. A click opens or closes the folder; a right-click only opens
  // the menu.
  const folderRow = (f: ChatFolder) => {
    const inside = chats.filter((c) => c.folder === f.id);
    const isOpen = open.has(f.id);
    return (
      <div key={f.id} className={`folder ${dropOn === f.id ? "drop" : ""}`} {...dropProps(f.id)}>
        <div
          className="chat-item folder-item"
          onClick={() => renamingFolder !== f.id && setFolderOpen(f.id, !isOpen)}
          onContextMenu={renamingFolder === f.id ? undefined : (e) => {
            e.preventDefault();
            setMenu(null);
            setFolderMenu({ id: f.id, el: e.currentTarget, at: { x: e.clientX, y: e.clientY } });
          }}
          aria-expanded={isOpen} title={isOpen ? "Close folder" : "Open folder"}
        >
          <span className={`folder-chev ${isOpen ? "open" : ""}`}><IChevron size={13} /></span>
          <IFolder size={15} />
          {renamingFolder === f.id ? (
            <input
              className="rename-input" defaultValue={f.name} autoFocus
              onClick={(e) => e.stopPropagation()}
              onFocus={(e) => e.currentTarget.select()}
              onBlur={(e) => { onRenameFolder(f.id, e.currentTarget.value); setRenamingFolder(null); }}
              onKeyDown={(e) => {
                if (e.key === "Enter") e.currentTarget.blur();
                if (e.key === "Escape") setRenamingFolder(null);
              }}
            />
          ) : <span className="t">{f.name}</span>}
          {inside.length > 0 && <span className="folder-count">{inside.length}</span>}
          <button
            className="folder-new" aria-label={`New chat in ${f.name}`} title="New chat in this folder"
            onClick={(e) => { e.stopPropagation(); closeSearch(); setFolderOpen(f.id, true); onNewChatIn(f.id); }}
          >
            <IPlus size={14} />
          </button>
          <button
            className={`more ${folderMenu?.id === f.id ? "open" : ""}`} aria-label="Folder options"
            onClick={(e) => { e.stopPropagation(); setFolderMenu(folderMenu?.id === f.id ? null : { id: f.id, el: e.currentTarget }); }}
          >
            <IMore />
          </button>
        </div>
        {isOpen && (
          <div className="folder-chats">
            {/* The new chat started from the folder's +, until it is sent. */}
            {newChatIn === f.id && (
              <div className="chat-item active new-chat-row" aria-current="page">
                {f.coding && <span className="pin" aria-hidden="true">&lt;/&gt;</span>}
                <span className="t">New chat</span>
              </div>
            )}
            {inside.map(chatRow)}
            {inside.length === 0 && newChatIn !== f.id && <div className="chat-empty">Drag a chat here, or use a chat's ··· menu.</div>}
          </div>
        )}
      </div>
    );
  };

  return (
    <aside className="sidebar">
      <div className="side-top">
        <button className="nav-item" onClick={() => { closeSearch(); onNewChat(); }}>
          <INew /> New chat <span className="kbd">Ctrl N</span>
        </button>
        {searching ? (
          <div className="side-search">
            <ISearch size={16} />
            <input
              ref={searchRef} value={query} placeholder="Search your chats"
              onChange={(e) => setQuery(e.target.value)}
              onKeyDown={(e) => e.key === "Escape" && closeSearch()}
            />
            <button className="icon-btn" style={{ width: 22, height: 22 }} onClick={closeSearch} aria-label="Close search">
              <IClose size={14} />
            </button>
          </div>
        ) : (
          <button className="nav-item" onClick={() => setSearching(true)}><ISearch /> Search chats</button>
        )}
        <button className={`nav-item ${view === "library" ? "active" : ""}`} onClick={() => onView("library")}>
          <ILibrary /> Library
        </button>
        <button className={`nav-item ${view === "models" ? "active" : ""}`} onClick={() => onView("models")}>
          <IChip /> AI models
        </button>
        <button className={`nav-item ${view === "scheduled" ? "active" : ""}`} onClick={() => onView("scheduled")}>
          <IClock /> Scheduled {scheduledCount > 0 && <span className="count">{scheduledCount}</span>}
        </button>
        <button className={`nav-item ${view === "data" ? "active" : ""}`} onClick={() => onView("data")}>
          <ITrash /> Delete my data
        </button>
      </div>

      <div className="side-section">
        <span className="label">{firstLabel}</span>
        {!query && (
          <button className="side-add" onClick={() => newFolder()} title="New folder" aria-label="New folder">
            <IPlus size={14} />
          </button>
        )}
      </div>
      <div className={`chat-list ${dropOn === "" ? "drop" : ""}`} {...dropProps("")}
        onScroll={(e) => e.currentTarget.style.setProperty("--under", `${Math.min(e.currentTarget.scrollTop, 24)}px`)} onDragLeave={(e) => e.currentTarget === e.target && setDropOn(null)}>
        {chats.length === 0 && folders.length === 0 && (
          <div className="chat-empty">{query ? "No chats match that." : "Your conversations will appear here."}</div>
        )}
        {query && chats.length === 0 && folders.length > 0 && <div className="chat-empty">No chats match that.</div>}
        {!query && folders.map(folderRow)}
        {!query && folders.length > 0 && pinned.length > 0 && (
          <div className="side-section"><span className="label">Pinned</span></div>
        )}
        {pinned.map(chatRow)}
        {(pinned.length > 0 || (!query && folders.length > 0)) && recent.length > 0 && (
          <div className="side-section"><span className="label">Recents</span></div>
        )}
        {recent.map(chatRow)}
      </div>

      <div className="side-bottom">
        <EngineLine engine={engine} title={modelTitle} hasModels={models.some((m) => m.installed)} />
        <button className={`nav-item ${view === "settings" ? "active" : ""}`} onClick={() => onView("settings")}>
          <ISettings /> Settings
        </button>
      </div>

      {menu && menuChat && (
        <Menu anchor={menu.el} at={menu.at} onClose={() => setMenu(null)} align="left">
          <button onClick={() => { setRenaming(menuChat.id); setMenu(null); }}><IEdit size={16} /> Rename</button>
          <button onClick={() => { onPin(menuChat.id, !menuChat.pinned); setMenu(null); }}>
            <IPin size={16} /> {menuChat.pinned ? "Unpin" : "Pin to top"}
          </button>
          <div className="sep" />
          <div className="menu-title"><span className="label">Move to folder</span></div>
          <div className="menu-scroll">
            {folders.map((f) => (
              <button key={f.id} onClick={() => { if (menuChat.folder !== f.id) onMoveChat(menuChat.id, f.id); setFolderOpen(f.id, true); setMenu(null); }}>
                <IFolder size={16} /> <span className="grow">{f.name}</span> {menuChat.folder === f.id && <ICheck size={14} />}
              </button>
            ))}
          </div>
          <button onClick={() => { newFolder(menuChat.id); setMenu(null); }}><IPlus size={16} /> New folder</button>
          {menuChat.folder && known.has(menuChat.folder) && (
            <button onClick={() => { onMoveChat(menuChat.id, ""); setMenu(null); }}><IClose size={16} /> Take out of folder</button>
          )}
          <div className="sep" />
          <button className="danger" onClick={() => { setConfirm(menuChat); setMenu(null); }}><ITrash size={16} /> Delete</button>
        </Menu>
      )}
      {folderMenu && menuFolder && (
        <Menu anchor={folderMenu.el} at={folderMenu.at} onClose={() => setFolderMenu(null)} align="left">
          <button onClick={() => { setRenamingFolder(menuFolder.id); setFolderMenu(null); }}><IEdit size={16} /> Rename</button>
          <div className="sep" />
          <button className="danger" onClick={() => { setConfirmFolder(menuFolder); setFolderMenu(null); }}><ITrash size={16} /> Delete folder</button>
        </Menu>
      )}
      {confirmFolder && (
        <Confirm
          title="Delete this folder?"
          body={<>“{confirmFolder.name}” will be removed. The chats in it are kept and go back to your other chats.</>}
          confirmLabel="Delete folder"
          onCancel={() => setConfirmFolder(null)}
          onConfirm={() => { onDeleteFolder(confirmFolder.id); setConfirmFolder(null); }}
        />
      )}
      {confirm && (
        <Confirm
          title="Delete this chat?"
          body={<>“{confirm.title || "New chat"}” will be permanently removed from this computer.</>}
          onCancel={() => setConfirm(null)}
          onConfirm={() => { onDelete(confirm.id); setConfirm(null); }}
        />
      )}
    </aside>
  );
}

function EngineLine({ engine, title, hasModels }: { engine: EngineState; title?: string; hasModels: boolean }) {
  let cls = "", text = "";
  switch (engine.status) {
    case "ready":
      cls = "ready"; text = title ? `${title} is ready` : "AI is ready";
      break;
    case "loading":
      cls = "loading"; text = title ? `Getting ${title} ready…` : "Getting the AI ready…";
      break;
    case "error":
      cls = "error"; text = "The AI had a problem";
      break;
    default:
      text = hasModels ? "AI sleeping — wakes when you chat" : "No AI model yet";
  }
  return (
    <div className="engine-status" title={engine.message || "The AI runs on this computer."}>
      <span className={`dot ${cls}`} />
      <span>{text}</span>
    </div>
  );
}
