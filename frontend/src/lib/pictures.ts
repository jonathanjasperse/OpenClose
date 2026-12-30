// Going from one picture of a chat to the next, on the computer and the phone.
import { useEffect } from "react";
import { replyParts } from "./reply";
import type { Action, LibFile, Shot } from "./types";

export type ChatPicture = { id: string; name: string; caption?: string };
type Holder = { content: string; auto?: boolean; actions?: Action[]; attachments?: LibFile[]; files?: LibFile[] };

export const shotPicture = (s: Shot): ChatPicture => ({ id: s.file, name: s.name || "OpenClose-" + s.file + ".png", caption: s.caption });

/** The pictures of a chat in the order they are shown, each one once. */
export function chatPictures(messages: (Holder | undefined)[]): ChatPicture[] {
  const all = new Map<string, ChatPicture>();
  const add = (p: ChatPicture) => { if (!all.has(p.id)) all.set(p.id, p); };
  for (const m of messages) {
    if (!m || m.auto) continue;
    for (const part of replyParts(m.content, m.actions)) if ("shots" in part) for (const a of part.shots) add(shotPicture(a.shot!));
    for (const f of [...m.attachments ?? [], ...m.files ?? []]) if (f.kind === "image") add({ id: f.id, name: f.name });
  }
  return [...all.values()];
}

/** Where a picture is among the others, and what opens the next or the last
 *  one, if there is one. The arrow keys do the same while it is shown. */
export function useTurn(list: ChatPicture[], id: string, url: (id: string) => string, open: (p: ChatPicture) => void) {
  const at = list.findIndex((p) => p.id === id);
  const turn = (by: 1 | -1) => {
    const next = at < 0 ? undefined : list[at + by];
    return next && (() => open(next));
  };
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (e.key !== "ArrowLeft" && e.key !== "ArrowRight" || e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
      // Not for the message box, which may still have the cursor.
      e.preventDefault();
      e.stopPropagation();
      turn(e.key === "ArrowRight" ? 1 : -1)?.();
    };
    window.addEventListener("keydown", key, true);
    return () => window.removeEventListener("keydown", key, true);
  });
  // The ones on either side are fetched ahead, so turning to them is instant.
  const beside = at < 0 ? "" : [list[at - 1]?.id, list[at + 1]?.id].filter(Boolean).join(" ");
  useEffect(() => { for (const p of beside.split(" ")) if (p) new Image().src = url(p); }, [beside]);
  return { at, turn };
}
