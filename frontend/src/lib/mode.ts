// Thinking is opt-in for every new conversation on desktop and phone.
import type { Mode } from "./types";

export const chatDefaults: Mode = { coding: false, folders: [], permission: "ask", effort: "off" };
export const codingDefaults: Mode = { coding: true, folders: [], permission: "yolo", effort: "off" };

/** The mode a conversation starts in, with its default effort and permission. */
export function defaultMode(coding: boolean, folders: string[] = []): Mode {
  return { ...(coding ? codingDefaults : chatDefaults), folders };
}
