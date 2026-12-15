import React from "react";
import { createRoot } from "react-dom/client";
import "@fontsource-variable/inter";
import "./styles/app.css";
import App from "./App";
import { EditorWindow } from "./components/EditorWindow";

// The code editor is a second copy of the app with only the Editor methods
// bound (see editor.go); the main window has App's as well.
const bound = (window as unknown as { go?: { main?: Record<string, unknown> } }).go?.main;
const editor = !!bound?.Editor && !bound?.App;

createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    {editor ? <EditorWindow /> : <App />}
  </React.StrictMode>,
);
