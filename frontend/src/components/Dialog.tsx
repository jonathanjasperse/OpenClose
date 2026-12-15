import type { ReactNode } from "react";
import { createPortal } from "react-dom";
import { IClose } from "./Icons";

/** A small window over the app with a title and a close button. */
export function Dialog({ title, close, children }: { title: string; close: () => void; children: ReactNode }) {
  return createPortal(
    <div className="modal-backdrop" onMouseDown={close} onKeyDown={(e) => { if (e.key === "Escape") close(); }}>
      <div className="modal code-dialog" role="dialog" aria-modal="true" aria-label={title} onMouseDown={(e) => e.stopPropagation()}>
        <div className="project-row">
          <h3>{title}</h3>
          <button className="icon-btn" autoFocus aria-label="Close" onClick={close}><IClose size={16} /></button>
        </div>
        {children}
      </div>
    </div>, document.body);
}
