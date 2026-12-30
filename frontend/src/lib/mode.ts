// Thinking is opt-in for every new conversation on desktop and phone.
import type { Mode, ModeName } from "./types";

export const chatDefaults: Mode = { coding: false, folders: [], permission: "ask", effort: "off" };
export const codingDefaults: Mode = { coding: true, folders: [], permission: "yolo", effort: "off" };
export const agentDefaults: Mode = { ...chatDefaults, agent: true };

/** Which of the three modes a chat, a folder or a new conversation is in. */
export const kindOf = (c: { coding?: boolean; agent?: boolean }): ModeName => (c.coding ? "coding" : c.agent ? "agent" : "chat");

/** The mode a conversation starts in, with its default effort and permission. */
export function defaultMode(kind: ModeName, folders: string[] = []): Mode {
  return { ...{ chat: chatDefaults, coding: codingDefaults, agent: agentDefaults }[kind], folders };
}
