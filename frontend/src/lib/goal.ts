// What an agent was left on with, in words for the page and the phone.
import type { Goal } from "./types";

/** "Tomorrow at 8:00 AM", "Tue, Dec 2 at 8:00 AM" … */
export function friendlyTime(d: Date): string {
  const now = new Date();
  const time = d.toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
  const tomorrow = new Date(now); tomorrow.setDate(now.getDate() + 1);
  if (d.toDateString() === now.toDateString()) return `Today at ${time}`;
  if (d.toDateString() === tomorrow.toDateString()) return `Tomorrow at ${time}`;
  const sameYear = d.getFullYear() === now.getFullYear();
  return `${d.toLocaleDateString([], { weekday: "short", month: "short", day: "numeric", year: sameYear ? undefined : "numeric" })} at ${time}`;
}

export const goalOn = (g?: Goal) => !!g && g.state !== "done";

/** Where a goal stands, in a few words. */
export function goalLine(g: Goal): string {
  switch (g.state) {
    case "working": return "Working on it";
    case "waiting": return `Looks again ${friendlyTime(new Date(g.next)).replace(/^Today at/, "at").replace(/^Tomorrow/, "tomorrow")}`;
    case "asking": return "Waiting for your answer";
    case "done": return "Reached";
  }
  return g.note || "Paused";
}

/** Whether a question is about using one of the user's apps. */
export const asksForApp = (question = "") => question.startsWith("Let the AI use ");

/** The two buttons under something the agent asks for: no, then yes. */
export const agentAnswers = (question = "") => (asksForApp(question) ? ["Don't allow", "Allow in this chat"]
  : question.includes("email") ? ["Don't send", "Send"] : ["Don't save", "Save"]);
