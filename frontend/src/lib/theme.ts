// The light and dark looks. Dark is the one to start with. The colours are
// CSS variables, which data-theme on the page switches. What is drawn without
// CSS, such as the terminal and the start screens' art, asks isLight and
// listens with onTheme.

const KEY = "theme";
const listeners = new Set<() => void>();

export const isLight = () => typeof document !== "undefined" && document.documentElement.dataset.theme === "light";

/** Calls f after the look has changed. Gives the function that stops it. */
export function onTheme(f: () => void): () => void {
  listeners.add(f);
  return () => { listeners.delete(f); };
}

export function setTheme(theme?: string | null) {
  const light = theme === "light";
  // Other windows hear of it through this (see followTheme).
  try { localStorage.setItem(KEY, light ? "light" : "dark"); } catch { /* It is in the settings too. */ }
  if (light === isLight()) return;
  if (light) document.documentElement.dataset.theme = "light";
  else delete document.documentElement.dataset.theme;
  listeners.forEach((f) => f());
}

/** Changes with the app's other windows. */
export function followTheme() {
  addEventListener("storage", (e) => { if (e.key === KEY && e.newValue) setTheme(e.newValue); });
}
