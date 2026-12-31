import React from "react";
import { createRoot } from "react-dom/client";
import { runCalculators } from "./lib/calculator";
import "@fontsource-variable/inter";
import "./styles/app.css";
import "./styles/code.css";
import "./styles/diagram-light.css";
import "./styles/shared.css";
import App from "./App";
import { EditorWindow } from "./components/EditorWindow";
import { OwnWindow } from "./components/OwnWindow";
import { separate, win } from "./lib/api";
import { followTheme, isLight, onTheme } from "./lib/theme";

// The code editor is a second copy of the app with only the Editor methods
// bound (see editor.go); the main window has App's as well.
const bound = (window as unknown as { go?: { main?: Record<string, unknown> } }).go?.main;
const editor = !!bound?.Editor && !bound?.App;
// So are the windows of a chat, a terminal or the browser, with Window's.

onTheme(() => win.look(isLight()));
followTheme();

runCalculators();
createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    {editor ? <EditorWindow /> : separate ? <OwnWindow /> : <App />}
  </React.StrictMode>,
);
