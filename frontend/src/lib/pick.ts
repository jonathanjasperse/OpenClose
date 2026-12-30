import type { ModelInfo, RemoteModel } from "./types";

/** A model that can be chosen: one installed on this computer or one that runs elsewhere. */
export interface Pick { id: string; name: string; note: string; vision: boolean; away?: RemoteModel }

export function picks(models: ModelInfo[], remote: RemoteModel[]): Pick[] {
  return [
    ...models.filter((m) => m.installed).map((m) => ({
      id: m.model.id, name: m.model.title, note: `${m.model.custom ? "Your file" : m.model.maker} · ${m.speedLabel}`, vision: m.model.vision,
    })),
    ...remote.map((m) => ({ id: m.id, name: m.name, note: m.where, vision: m.vision, away: m })),
  ];
}

/** The chosen model, or the first there is. */
export const picked = (list: Pick[], id: string) => list.find((m) => m.id === id) ?? list[0];

/** What it means that a model runs elsewhere, for whoever points at its sign. */
export const awayNote = (m: Pick["away"]) => m
  ? `Runs on ${m.own ? "your server " : ""}${m.where}, not on this computer. What is in the chat is sent there.` : "";
