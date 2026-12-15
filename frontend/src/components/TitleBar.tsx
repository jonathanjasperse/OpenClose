import { useState } from "react";
import type { Mode, Project } from "../lib/types";
import type { TaskList } from "../lib/tasks";
import { ModeSwitch } from "./Coding";
import { Menu } from "./Popover";
import { api, errText, win } from "../lib/api";
import { ICheck, IClose, ICode, IFolder, IMax, IMin, ISidebar, ITasks } from "./Icons";

export function TitleBar({
  platform, title, onToggleSidebar, mode, onMode, tasks, working, editorProjects, onError,
}: {
  mode: Mode; onMode: (next: Mode) => void; platform: string; title: string; onToggleSidebar: () => void;
  /** The AI's newest task list in the open chat, if it made one. */
  tasks?: TaskList | null;
  /** The AI is still working, so the list may change. */
  working?: boolean;
  /** The project folders the open coding chat works in, which the IDE
   *  button opens in the code editor window. */
  editorProjects?: Project[];
  onError?: (message: string) => void;
}) {
  const mac = platform === "darwin";
  return (
    <div className={`titlebar ${mac ? "mac" : ""}`} onDoubleClick={() => !mac && win.toggleMaximise()}>
      <div className="title-tools">
        <button className="tb-btn" onClick={onToggleSidebar} title="Show or hide the sidebar" onDoubleClick={(e) => e.stopPropagation()}>
          <ISidebar size={18} />
        </button>
        <ModeSwitch mode={mode} change={onMode} />
      </div>
      <div className="center">
        <span className="center-title">{title}</span>
        {!!editorProjects?.length && <IDEButton projects={editorProjects} onError={onError} />}
      </div>
      {tasks && <TasksButton list={tasks} working={!!working} />}
      {!mac && (
        <div className="win-controls" onDoubleClick={(e) => e.stopPropagation()}>
          <button onClick={() => win.minimise()} aria-label="Minimize"><IMin size={16} /></button>
          <button onClick={() => win.toggleMaximise()} aria-label="Maximize"><IMax size={13} /></button>
          <button className="close" onClick={() => win.quit()} aria-label="Close"><IClose size={16} /></button>
        </div>
      )}
      {mac && <div style={{ width: 12 }} />}
    </div>
  );
}

/** Opens the files of the chat's project folder in the code editor window.
 *  With several folders, it asks which. */
function IDEButton({ projects, onError }: { projects: Project[]; onError?: (message: string) => void }) {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const several = projects.length > 1;
  const open = (id: string) => api.openEditor(id).catch((e) => onError?.(errText(e)));
  return <>
    <button className="tb-btn tb-ide" aria-haspopup={several ? "menu" : undefined} aria-expanded={several ? !!anchor : undefined}
      onClick={(e) => (several ? setAnchor(anchor ? null : e.currentTarget) : open(projects[0].id))}
      onDoubleClick={(e) => e.stopPropagation()}
      title={several ? "Open a project folder's files in a code editor window" : `Open the files of ${projects[0].name} in a code editor window`}>
      <ICode size={14} /> IDE
    </button>
    {anchor && <Menu anchor={anchor} onClose={() => setAnchor(null)} width={250}>
      <div className="menu-title label">Open in the code editor</div>
      {projects.map((p) => <button key={p.id} title={p.path} onClick={() => { setAnchor(null); open(p.id); }}>
        <IFolder size={16} /><span className="grow">{p.name}</span>
      </button>)}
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
