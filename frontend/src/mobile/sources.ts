// The websites a reply took something from, shown by their own icons: beside
// what they are cited for, and together under the reply.
import type { Source } from "../lib/types";

const esc = (s: string) => s.replace(/[&<>"]/g, (c) => `&#${c.charCodeAt(0)};`);

/** Where the page finds a website's icon, which the computer keeps with the
 *  chat, or "" when there is none to ask for. */
export function iconURL(chat: string, page: string): string {
  try {
    const u = new URL(page);
    return chat && /^https?:$/.test(u.protocol) && !u.port && /^[a-z0-9.-]+\.[a-z][a-z0-9-]+$/.test(u.hostname) ? `/icon/${chat}/${u.hostname}` : "";
  } catch { return ""; }
}

export const siteName = (s: Source) => s.site || s.title;

/** One source for each website, in the order they were used. */
export const eachSite = (sources: Source[]) => sources.filter((s, i) => sources.findIndex((o) => siteName(o) === siteName(s)) === i);

/** How each icon sits in its circle, by its address, once it is here. Until
 *  then, and when a website has none, its first letter shows. */
export const looks = new Map<string, string>();

/** Shows an icon that has loaded. One that reaches all four sides fills the
 *  circle, and a smaller drawing gets some room around it. */
export function settle(img: HTMLImageElement) {
  const src = img.getAttribute("src") ?? "";
  let look = looks.get(src);
  if (!look) {
    const c = document.createElement("canvas");
    c.width = c.height = 16;
    const g = c.getContext("2d");
    g?.drawImage(img, 0, 0, 16, 16);
    look = g && [[8, 1], [8, 14], [1, 8], [14, 8]].every(([x, y]) => g.getImageData(x, y, 1, 1).data[3] > 200) ? "fill" : "fit";
    looks.set(src, look);
  }
  img.className = look;
}

/** Turns the numbers that cite a source into its icon and name. Where several
 *  stand in a row, the first shows its name and the others only their icon,
 *  until they are tapped, which puts them in named. */
export function nameCites(html: string, sources: Source[] | undefined, chat: string, named: Set<string>): string {
  let end = -1;
  return html.replace(/<a class="cite" data-cite="(\d+)">\d+<\/a>/g, (cite: string, n: string, at: number) => {
    const s = sources?.find((o) => String(o.n) === n);
    if (!s) return cite;
    const next = end >= 0 && !html.slice(end, at).trim();
    end = at + cite.length;
    const name = esc(siteName(s)), src = iconURL(chat, s.url);
    return `<a class="cite site${next && !named.has(n) ? " short" : ""}" data-cite="${n}" aria-label="Source, ${name}">` +
      `<span class="site-icon">${esc(siteName(s).slice(0, 1).toUpperCase())}${src && `<img src="${src}" alt="" class="${looks.get(src) ?? ""}">`}</span>` +
      `<span class="site-name">${name}</span></a>`;
  });
}
