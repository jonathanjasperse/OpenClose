import type { Action, Chat, Live } from "./types";

/** One line of the task list the AI keeps while it works on a coding job. */
export interface Task { text: string; state: "done" | "doing" | "todo" }

/** The AI's newest task list in a chat, and whether it belongs to an earlier
 *  reply than the newest one. */
export interface TaskList { tasks: Task[]; done: number; earlier: boolean }

// The app answers each task list update with "Task list, 2 of 5 done:" and
// then one line per task: "[x] …" when done, "[>] …" for the one being worked
// on, "[ ] …" when still to do (see internal/coding/tasks.go).
const head = "Task list, ";
const marks: Record<string, Task["state"]> = { "[x] ": "done", "[>] ": "doing", "[ ] ": "todo" };

/** The list in the result of one task list update, or null. */
export function tasksIn(result: string): Task[] | null {
  if (!result.startsWith(head)) return null;
  const at = result.indexOf(":\n");
  if (at < 0) return null;
  const tasks: Task[] = [];
  for (const line of result.slice(at + 2).split("\n")) {
    const state = marks[line.slice(0, 4)];
    if (state && line.slice(4).trim()) tasks.push({ text: line.slice(4).trim(), state });
  }
  return tasks.length ? tasks : null;
}

function newest(actions?: Action[]): Task[] | null {
  for (let i = (actions?.length ?? 0) - 1; i >= 0; i--) {
    const list = tasksIn(actions![i].result);
    if (list) return list;
  }
  return null;
}

/** The newest task list in a chat: from the reply being written if it has
 *  one, otherwise from the latest reply that made one. */
export function latestTasks(chat: Chat | null, live?: Live): TaskList | null {
  if (!chat?.coding) return null;
  const make = (tasks: Task[], earlier: boolean): TaskList =>
    ({ tasks, done: tasks.filter((t) => t.state === "done").length, earlier });
  const now = newest(live?.actions);
  if (now) return make(now, false);
  let replies = live ? 1 : 0; // a reply still being written is the newest
  for (let i = chat.messages.length - 1; i >= 0; i--) {
    const m = chat.messages[i];
    if (m.role !== "assistant") continue;
    replies++;
    const list = newest(m.actions);
    if (list) return make(list, replies > 1);
  }
  return null;
}
