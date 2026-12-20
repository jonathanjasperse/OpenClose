// Defaults for each mode. Coding starts ready to work: thinking off and YOLO.
import type { Mode } from "./types";

export const chatDefaults: Mode = { coding: false, folders: [], permission: "ask", effort: "" };
export const codingDefaults: Mode = { coding: true, folders: [], permission: "yolo", effort: "off" };

/** The mode a conversation starts in, with its default effort and permission. */
export function defaultMode(coding: boolean, folders: string[] = []): Mode {
  return { ...(coding ? codingDefaults : chatDefaults), folders };
}
