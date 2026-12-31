import { useState, type ReactNode } from "react";
import type { Mode, Project } from "../lib/types";
import type { TaskList } from "../lib/tasks";
import { ModeSwitch } from "./Coding";
import { Menu } from "./Popover";
import { api, errText, win } from "../lib/api";
import { IBack, ICheck, IClose, ICode, IEye, IFolder, IFolderPlus, IMax, IMin, IMoon, IPanel, ISidebar, ISun, ITasks } from "./Icons";

export function TitleBar({
  platform, title, onToggleSidebar, mode, onMode, tasks, working, editorProjects, idePicker, onError, onProjectAdded, panel, onPanel, watched, controlled, onBack, light, onLight, update,
}: {
  /** Set while the notice about a newer version is hidden with the sidebar. */
  update?: string;
  /** Which look the app has, and the switch for it. */
  light: boolean;
  onLight: (light: boolean) => void;
  /** This is a chat's own window; puts it back in the main one. */
  onBack?: () => void;
  mode: Mode; onMode: (next: Mode) => void; platform: string; title: string; onToggleSidebar: () => void;
  /** The AI's newest task list in the open chat, if it made one. */
  tasks?: TaskList | null;
  /** The AI is still working, so the list may change. */
  working?: boolean;
  /** The project folders the open coding chat works in, which the IDE
   *  button opens in the code editor window. */
  editorProjects?: Project[];
  /** The IDE button shows in coding mode even when no folder is chosen. It
   *  then lists every project folder to pick from. */
  idePicker?: boolean;
  onError?: (message: string) => void;
  /** A folder was just added, so the app's project list can include it. */
  onProjectAdded?: (project: Project) => void;
  /** The browser and terminal panel is open. */
  panel?: boolean;
  /** Shows or hides that panel. Only coding mode has it. */
  onPanel?: () => void;
  /** The paired phone is looking at this computer's screen. */
  watched?: boolean;
  /** It may also use the mouse and keyboard. */
  controlled?: boolean;
}) {
  const mac = platform === "darwin";
  const ide = editorProjects && (editorProjects.length > 0 || idePicker) && <IDEButton projects={editorProjects} pick={!!idePicker} onError={onError} onProjectAdded={onProjectAdded} />;
  if (onBack) return <OwnTitleBar mac={mac} title={title || "New chat"} onBack={onBack}>{ide}{tasks && <TasksButton list={tasks} working={!!working} />}</OwnTitleBar>;
  return (
    <div className={`titlebar ${mac ? "mac" : ""}`} onDoubleClick={() => !mac && win.toggleMaximise()}>
      <div className="title-tools">
        <button className="tb-btn" onClick={onToggleSidebar} title="Show or hide the sidebar" onDoubleClick={(e) => e.stopPropagation()}>
          <ISidebar size={18} />
        </button>
        <ModeSwitch mode={mode} change={onMode} />
        {update && <button className="tb-btn tb-update" onClick={onToggleSidebar} onDoubleClick={(e) => e.stopPropagation()} title={`OpenClose ${update} is out. Click to see it`}>Update</button>}
      </div>
      <div className="center">
        <span className="center-title">{title}</span>
        {ide}
      </div>
      {watched && <span className="tb-watched" role="status" title="You can turn this off in Settings, under Android phone"><IEye size={14} /> {controlled ? "Your phone can see and control this computer" : "Your phone is showing this screen"}</span>}
      {tasks && <TasksButton list={tasks} working={!!working} />}
      <button className="tb-btn" onClick={() => onLight(!light)} onDoubleClick={(e) => e.stopPropagation()}
        title={light ? "Switch to dark mode" : "Switch to light mode"} aria-label={light ? "Switch to dark mode" : "Switch to light mode"}>
        {light ? <IMoon size={17} /> : <ISun size={17} />}
      </button>
      {onPanel && <button className="tb-btn tb-panel" aria-pressed={!!panel} onClick={onPanel} onDoubleClick={(e) => e.stopPropagation()}
        title="Show or hide the panel with a browser for your local pages and a terminal">
        <IPanel size={18} />
      </button>}
      {!mac && <WindowButtons />}
      {mac && <div style={{ width: 12 }} />}
    </div>
  );
}

/** The title bar of a window of its own. */
export function OwnTitleBar({ mac, title, icon, onBack, children }: {
  mac: boolean; title: string; icon?: ReactNode; onBack: () => void; children?: ReactNode;
}) {
  return (
    <div className={`titlebar own ${mac ? "mac" : ""}`} onDoubleClick={() => !mac && win.toggleMaximise()}>
      {icon}
      <span className="own-title">{title}</span>
      {children}
      <button className="tb-btn" onClick={onBack} onDoubleClick={(e) => e.stopPropagation()} title="Put this back in the main window" aria-label="Put this back in the main window"><IBack size={16} /></button>
      {!mac && <WindowButtons />}
      {mac && <div style={{ width: 8 }} />}
    </div>
  );
}

function WindowButtons() {
  return (
    <div className="win-controls" onDoubleClick={(e) => e.stopPropagation()}>
      <button onClick={() => win.minimise()} aria-label="Minimize"><IMin size={16} /></button>
      <button onClick={() => win.toggleMaximise()} aria-label="Maximize"><IMax size={13} /></button>
      <button className="close" onClick={() => win.quit()} aria-label="Close"><IClose size={16} /></button>
    </div>
  );
}

/** Opens the files of the chat's project folder in the code editor window.
 *  With several folders, it asks which. */
function IDEButton({ projects, pick, onError, onProjectAdded }: {
  projects: Project[]; pick: boolean; onError?: (message: string) => void;
  onProjectAdded?: (project: Project) => void;
}) {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const [adding, setAdding] = useState(false);
  const several = pick || projects.length > 1;
  const open = (id: string) => api.openEditor(id).catch((e) => onError?.(errText(e)));
  const add = async () => {
    if (adding) return;
    setAdding(true);
    try {
      const p = await api.addProject();
      if (p) {
        onProjectAdded?.(p);
        setAnchor(null);
        open(p.id);
      }
    } catch (e) { onError?.(errText(e)); }
    finally { setAdding(false); }
  };
  return <>
    <button className="tb-btn tb-ide" aria-haspopup={several ? "menu" : undefined} aria-expanded={several ? !!anchor : undefined}
      onClick={(e) => (several ? setAnchor(anchor ? null : e.currentTarget) : open(projects[0].id))}
      onDoubleClick={(e) => e.stopPropagation()}
      title={several ? "Open a project folder's files in a code editor window" : `Open the files of ${projects[0]?.name} in a code editor window`}>
      <ICode size={14} /> IDE
    </button>
    {anchor && <Menu anchor={anchor} onClose={() => setAnchor(null)} width={250}>
      <div className="menu-title label">Open in the code editor</div>
      {projects.length === 0 && <div className="menu-foot">No project folders yet.</div>}
      {projects.map((p) => <button key={p.id} title={p.path} onClick={() => { setAnchor(null); open(p.id); }}>
        <IFolder size={16} /><span className="grow">{p.name}</span>
      </button>)}
      <div className="sep" />
      <button disabled={adding} onClick={add} title="Choose another folder to open in the code editor">
        <IFolderPlus size={16} /><span className="grow">{adding ? "Adding…" : "Add folder"}</span>
      </button>
    </Menu>}
  </>;
}

/** Opens the AI's task list for the coding job in this chat. */
function TasksButton({ list, working }: { list: TaskList; working: boolean }) {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const { tasks, done } = list;
  return <>
    <button className="tb-btn tb-tasks" aria-haspopup="dialog" aria-expanded={!!anchor}
      onClick={(e) => setAnchor(anchor ? null : e.currentTarget)} onDoubleClick={(e) => e.stopPropagation()}
      title="See the steps the AI planned for this job and how far it has got">
      <ITasks size={15} /> View tasks <span className="tb-count">{done}/{tasks.length}</span>
    </button>
    {anchor && <Menu anchor={anchor} onClose={() => setAnchor(null)} align="right" width={340}>
      <div className="task-head">
        <span className="label">The AI's tasks</span>
        <span>{done === tasks.length ? "All done" : `${done} of ${tasks.length} done`}</span>
      </div>
      <ol className="task-list" aria-label="The AI's tasks">
        {tasks.map((t, i) => <li key={i} className={t.state}>
          <span className="task-mark" aria-hidden>{t.state === "done" && <ICheck size={11} />}</span>
          <span className="task-text">{t.text}</span>
          <span className="sr-only">{t.state === "done" ? " (done)" : t.state === "doing" ? " (working on it now)" : ""}</span>
        </li>)}
      </ol>
      {(list.earlier || working) && <div className="menu-foot">
        {list.earlier ? "From an earlier reply in this chat." : "Updates as the AI works."}
      </div>}
    </Menu>}
  </>;
}
