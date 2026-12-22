// Finding the address a program printed when it started serving a page.
const ansi = /\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-Z\\-_])/g;
const local = /https?:\/\/(?:localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1?\]|[a-z0-9-]+\.localhost)(?::\d{1,5})?(?:\/[^\s"'<>)\]]*)?/gi;

export const isLocal = (url: string) => {
  try {
    const h = new URL(url).hostname;
    return h === "localhost" || h === "127.0.0.1" || h === "0.0.0.0" || h === "[::1]" || h === "[::]" || h.endsWith(".localhost");
  } catch { return false; }
};

/** The last address on this computer in what a terminal printed, or "". An
 *  address at the very end may still be arriving, so it waits for more. */
export function lastAddress(text: string): string {
  const plain = text.replace(ansi, "");
  let found = "";
  for (const m of plain.matchAll(local)) {
    if (m.index + m[0].length < plain.length) found = m[0];
  }
  return found.replace(/[.,;:]+$/, "").replace(/\/\/(0\.0\.0\.0|\[::1?\])/, "//localhost");
}
