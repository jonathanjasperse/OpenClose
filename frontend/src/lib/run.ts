// How a command in a reply gets to the user's terminal: the app gives this in
// coding mode, and the Run button on the command calls it.
import { createContext } from "react";

/** Runs commands in the user's terminal. `at` is the button they clicked. */
export type RunCommands = (commands: string[], at: HTMLElement) => void;

export const RunContext = createContext<RunCommands | null>(null);
