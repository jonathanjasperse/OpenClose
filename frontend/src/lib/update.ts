// When the notice about a newer version shows, on the computer and the phone.

export interface Newer { version: string; state: string }
type Kept = Pick<Storage, "getItem" | "setItem">;

const key = "updateLater";
const days = 3;

/** Hides the notice about this version for three days. */
export function putOff(u: Newer, kept: Kept, now: number) {
  kept.setItem(key, JSON.stringify({ version: u.version, until: now + days * 86400e3 }));
}

/** Whether to tell the user about this version now. One that is on its way
 *  shows how far it is, even if it was put off before. */
export function showNotice(u: Newer | undefined, kept: Kept, now: number): boolean {
  if (!u?.version) return false;
  if (u.state === "downloading") return true;
  try {
    const later = JSON.parse(kept.getItem(key) || "null");
    // A clock that was set back can't hide it for longer.
    return !later || later.version !== u.version || now >= later.until || later.until - now > days * 86400e3;
  } catch { return true; }
}
