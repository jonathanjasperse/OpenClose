// How a command in a reply gets to the user's terminal: the app gives this in
// coding mode, and the Run button on the command calls it. A command they ran
// before says when.
import { createContext } from "react";

/** Runs commands in the user's terminal. `at` is the button they clicked. */
export type RunCommands = (commands: string[], at: HTMLElement) => void;

export interface Runner {
  run: RunCommands;
  /** When each command of this chat was last run. The lines of one that has
   *  several are joined, as in the store. */
  ran: Record<string, number>;
}

export const RunContext = createContext<Runner | null>(null);

/** When a command was run, short enough to stand beside it. */
export function ranAt(at: number, now = new Date()): string {
  const d = new Date(at);
  if (d.toDateString() === now.toDateString()) return `Ran ${d.toLocaleTimeString([], { hour: "numeric", minute: "2-digit" })}`;
  const before = new Date(now);
  before.setDate(now.getDate() - 1);
  if (d.toDateString() === before.toDateString()) return "Ran yesterday";
  return `Ran ${d.toLocaleDateString([], { month: "short", day: "numeric", year: d.getFullYear() === now.getFullYear() ? undefined : "numeric" })}`;
}

/** Puts that beside the commands in a reply that were run before. */
export function markRan(box: HTMLElement, ran: Record<string, number>) {
  for (const button of box.querySelectorAll<HTMLElement>("[data-run]")) {
    const at = ran[(JSON.parse(button.dataset.run!) as string[]).join("\n")];
    if (!at) continue;
    button.parentElement!.dataset.ran = ranAt(at);
    const label = `Run again in your terminal. You last ran it on ${new Date(at).toLocaleString([], { dateStyle: "medium", timeStyle: "short" })}.`;
    button.title = `${label} Undo doesn't cover what it does.`;
    button.setAttribute("aria-label", label);
  }
}
