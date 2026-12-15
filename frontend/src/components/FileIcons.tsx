// Small icons for the editor's file list, one per kind of file. Most use
// the colours code is shown in (blues, cyans, ambers, yellows and greys) and
// leave out red, green and purple, which mean other things in the app. The
// most common languages wear their own bright colours instead, the ones
// people know them by from other code editors.
import type { ReactElement } from "react";

// The languages' own colours.
const brand = {
  js: "#f7df1e",
  ts: "#3178c6",
  html: "#e44d26",
  css: "#42a5f5",
  go: "#00add8",
  c: "#3d8fd6",
  cpp: "#00599c",
};

const blue = "#7cc4fa";
const deep = "#4a90d9";
const cyan = "#67d4e8";
const sky = "#a9c8f5";
const amber = "#e8b878";
const orange = "#e8a06a";
const yellow = "#f2d47c";
const grey = "#a8a39c";
const ink = "#191714";

const line = { fill: "none", strokeWidth: 1.3, strokeLinecap: "round", strokeLinejoin: "round" } as const;

/** A label on a filled square, like the TS and JS marks. */
const badge = (bg: string, fg: string, label: string, size = 6.6) => <>
  <rect x="1.5" y="2.5" width="13" height="11" rx="2.2" fill={bg} />
  <text x="8" y={8 + size * 0.36} textAnchor="middle" fontSize={size} fill={fg}>{label}</text>
</>;

/** A label on a hexagon, for the C family. */
const hex = (bg: string, label: string, size = 6, fg = ink) => <>
  <path d="M8 1.2 14 4.6v6.8L8 14.8 2 11.4V4.6Z" fill={bg} />
  <text x="8" y={8 + size * 0.36} textAnchor="middle" fontSize={size} fill={fg}>{label}</text>
</>;

const page = (c: string) => <path {...line} stroke={c} d="M9.5 1.5H4A1.5 1.5 0 0 0 2.5 3v10A1.5 1.5 0 0 0 4 14.5h8a1.5 1.5 0 0 0 1.5-1.5V5.5ZM9.5 1.5v4h4" />;

const glyphs: Record<string, ReactElement> = {
  react: <>
    <g {...line} stroke={cyan} strokeWidth={1.05}>
      <ellipse cx="8" cy="8" rx="6.6" ry="2.5" />
      <ellipse cx="8" cy="8" rx="6.6" ry="2.5" transform="rotate(60 8 8)" />
      <ellipse cx="8" cy="8" rx="6.6" ry="2.5" transform="rotate(120 8 8)" />
    </g>
    <circle cx="8" cy="8" r="1.35" fill={cyan} />
  </>,
  ts: badge(brand.ts, "#fff", "TS"),
  js: badge(brand.js, "#1b1b1b", "JS"),
  json: <path {...line} stroke={yellow} strokeWidth={1.4} d="M5.5 2.5c-1.5 0-2 .6-2 2v1.4c0 1-.5 1.6-1.5 2.1 1 .5 1.5 1.1 1.5 2.1v1.4c0 1.4.5 2 2 2M10.5 2.5c1.5 0 2 .6 2 2v1.4c0 1 .5 1.6 1.5 2.1-1 .5-1.5 1.1-1.5 2.1v1.4c0 1.4-.5 2-2 2" />,
  html: <path {...line} stroke={brand.html} strokeWidth={1.6} d="M5 4.5 1.8 8 5 11.5M11 4.5 14.2 8 11 11.5M9.2 3.2 6.8 12.8" />,
  xml: <path {...line} stroke={sky} strokeWidth={1.5} d="M5 4.5 1.8 8 5 11.5M11 4.5 14.2 8 11 11.5M9.2 3.2 6.8 12.8" />,
  css: <path {...line} stroke={brand.css} strokeWidth={1.5} d="M6.4 2.5 5.2 13.5M11 2.5 9.8 13.5M2.8 6h11M2.2 10h11" />,
  sass: <path {...line} stroke={sky} strokeWidth={1.4} d="M6.4 2.5 5.2 13.5M11 2.5 9.8 13.5M2.8 6h11M2.2 10h11" />,
  md: <>
    <rect {...line} stroke={sky} x="1.5" y="3.5" width="13" height="9" rx="2" />
    <path {...line} stroke={sky} d="M4 10.3V5.7l2 2.4 2-2.4v4.6M11 5.7v4.6M9.4 8.7l1.6 1.6 1.6-1.6" />
  </>,
  py: <>
    <path fill={blue} d="M7.9 1.5c-3.2 0-3 1.4-3 1.4v1.5H8v.5H3.6S1.5 4.6 1.5 7.9s1.8 3.2 1.8 3.2h1.1V9.5s-.1-1.8 1.8-1.8h3.1s1.7 0 1.7-1.7V3.2s.3-1.7-3.1-1.7Z" />
    <path fill={yellow} d="M8.1 14.5c3.2 0 3-1.4 3-1.4v-1.5H8v-.5h4.4s2.1.2 2.1-3.1-1.8-3.2-1.8-3.2h-1.1v1.6s.1 1.8-1.8 1.8H6.7S5 8.2 5 9.9v2.9s-.3 1.7 3.1 1.7Z" />
    <circle cx="6.3" cy="3" r=".6" fill={ink} /><circle cx="9.7" cy="13" r=".6" fill={ink} />
  </>,
  go: <text x="8" y="10.9" textAnchor="middle" fontSize="7.8" fontStyle="italic" fill={brand.go}>GO</text>,
  rs: <>
    <circle {...line} stroke={orange} cx="8" cy="8" r="6" strokeWidth={1.9} strokeDasharray="1.25 1.1" strokeLinecap="butt" />
    <circle {...line} stroke={orange} cx="8" cy="8" r="4.3" />
    <text x="8" y="10.2" textAnchor="middle" fontSize="6" fill={orange}>R</text>
  </>,
  c: hex(brand.c, "C", 7, "#fff"),
  cpp: hex(brand.cpp, "C++", 4.6, "#fff"),
  cs: hex(sky, "C#", 5.6),
  java: <path {...line} stroke={amber} d="M3.5 7.5h7v2.8a3.2 3.2 0 0 1-3.2 3.2h-.6a3.2 3.2 0 0 1-3.2-3.2ZM10.5 8.3h.8a1.6 1.6 0 0 1 0 3.2h-1M6 2.3c-.7.9.7 1.6 0 2.5M8.3 2.3c-.7.9.7 1.6 0 2.5" />,
  kt: <path fill={amber} d="M2.5 2.5h11L8 8l5.5 5.5h-11Z" />,
  swift: badge(orange, ink, "S", 7.5),
  rb: <path {...line} stroke={amber} d="M4.5 2.5h7l3 3.5L8 13.5 1.5 6ZM1.5 6h13M5.6 6 8 13.5 10.4 6M4.5 2.5 5.6 6 8 2.5l2.4 3.5 1.1-3.5" />,
  php: <>
    <ellipse cx="8" cy="8" rx="6.6" ry="4.2" fill={sky} />
    <text x="8" y="9.7" textAnchor="middle" fontSize="4.8" fill={ink}>php</text>
  </>,
  lua: <><circle cx="7.5" cy="8.5" r="5.5" fill={deep} /><circle cx="9.6" cy="6.4" r="1.6" fill="#fff" /><circle cx="13.6" cy="2.4" r="1.1" fill={deep} /></>,
  shell: <><rect {...line} stroke={grey} x="1.5" y="2.5" width="13" height="11" rx="2" /><path {...line} stroke={grey} d="m4.5 6.2 2 1.8-2 1.8M8 10.2h3.5" /></>,
  ps: <><rect x="1.5" y="2.5" width="13" height="11" rx="2" fill={deep} /><path {...line} stroke="#fff" strokeWidth={1.4} d="m4.5 6.2 2 1.8-2 1.8M8 10.2h3.5" /></>,
  config: <>
    <path {...line} stroke={grey} d="M2.5 4.5h11M2.5 8h11M2.5 11.5h11" />
    <circle cx="5.5" cy="4.5" r="1.5" fill={grey} /><circle cx="10.5" cy="8" r="1.5" fill={grey} /><circle cx="6.5" cy="11.5" r="1.5" fill={grey} />
  </>,
  image: <><rect {...line} stroke={sky} x="1.5" y="2.5" width="13" height="11" rx="2" /><circle cx="5.5" cy="6" r="1.3" fill={sky} /><path {...line} stroke={sky} d="m2 12 4-4 3 3 2-2 3.5 3.5" /></>,
  audio: <><path {...line} stroke={yellow} d="M6 12.2V3.6l7.2-1.6v8.6" /><circle cx="4.2" cy="12.2" r="1.8" fill={yellow} /><circle cx="11.4" cy="10.6" r="1.8" fill={yellow} /></>,
  video: <><rect {...line} stroke={cyan} x="1.5" y="3.5" width="9.5" height="9" rx="1.8" /><path {...line} stroke={cyan} d="m11 6.6 3.5-2v6.8l-3.5-2" /></>,
  font: <path {...line} stroke={grey} strokeWidth={1.4} d="M3 13.5 7.2 2.5h1.6L13 13.5M5 9.2h6" />,
  archive: <><rect {...line} stroke={amber} x="2" y="2.5" width="12" height="11" rx="1.5" /><path {...line} stroke={amber} d="M8 2.5v1.2M8 5v1.2M8 7.5v1.2" /><rect x="6.7" y="9.4" width="2.6" height="2.6" rx=".6" fill={amber} /></>,
  pdf: <>{page(amber)}<text x="8" y="12" textAnchor="middle" fontSize="4.4" fill={amber}>PDF</text></>,
  text: <>{page(grey)}<path {...line} stroke={grey} d="M5 8.5h6M5 11h4" /></>,
  lock: <><rect x="3" y="7" width="10" height="7" rx="1.5" fill={grey} /><path {...line} stroke={grey} strokeWidth={1.5} d="M5.2 7V5.2a2.8 2.8 0 0 1 5.6 0V7" /></>,
  git: <g {...line} stroke={orange}><circle cx="4.5" cy="3.5" r="1.6" /><circle cx="4.5" cy="12.5" r="1.6" /><circle cx="11.5" cy="5.5" r="1.6" /><path d="M4.5 5.1v5.8M11.5 7.1c0 2.6-3.4 2.4-6 4" /></g>,
  docker: <g fill={blue}>
    <path d="M1.5 8.5h12.3c.4-1.2 1.2-1.6 1.7-1.6-.2 3.8-3 6.6-7.5 6.6-3.3 0-5.6-1.6-6.5-5Z" />
    <rect x="3" y="6" width="2" height="1.8" rx=".3" /><rect x="5.6" y="6" width="2" height="1.8" rx=".3" /><rect x="8.2" y="6" width="2" height="1.8" rx=".3" />
    <rect x="5.6" y="3.6" width="2" height="1.8" rx=".3" /><rect x="8.2" y="3.6" width="2" height="1.8" rx=".3" />
  </g>,
  make: <path {...line} stroke={sky} d="M10.6 2a3.4 3.4 0 0 0-3.2 4.5l-4.9 4.9a1.5 1.5 0 0 0 2.1 2.1l4.9-4.9A3.4 3.4 0 0 0 14 5.4l-2 2-1.9-.5-.5-1.9 2-2a3.4 3.4 0 0 0-1-1Z" />,
  db: <g {...line} stroke={yellow}><ellipse cx="8" cy="4" rx="5.5" ry="2" /><path d="M2.5 4v8c0 1.1 2.5 2 5.5 2s5.5-.9 5.5-2V4M2.5 8c0 1.1 2.5 2 5.5 2s5.5-.9 5.5-2" /></g>,
  vue: <><path fill={cyan} d="M1.3 2.5h2.9L8 9l3.8-6.5h2.9L8 14Z" /><path fill="#2b5863" d="M4.2 2.5h2.2L8 5.2l1.6-2.7h2.2L8 9Z" /></>,
  svelte: badge(orange, ink, "S", 7.5),
  readme: <><circle {...line} stroke={sky} cx="8" cy="8" r="6.2" /><path {...line} stroke={sky} strokeWidth={1.5} d="M8 7.3v4" /><circle cx="8" cy="4.9" r=".95" fill={sky} /></>,
  license: <g {...line} stroke={yellow}><circle cx="8" cy="6.3" r="3.8" /><path d="m5.9 9.5-1 4.8L8 12.7l3.1 1.6-1-4.8" /></g>,
  binary: <>{page(grey)}<text x="8" y="12" textAnchor="middle" fontSize="4.6" fill={grey}>01</text></>,
  plugin: <path {...line} stroke={yellow} d="M6 2.5v3M10 2.5v3M4 5.5h8v2.3a4 4 0 0 1-8 0ZM8 11.8v2.7" />,
  wasm: badge(sky, ink, "WA", 6),
  file: page(grey),
};

const byName: Record<string, string> = {
  "package-lock.json": "lock", "yarn.lock": "lock", "pnpm-lock.yaml": "lock", "bun.lockb": "lock", "go.sum": "lock", "cargo.lock": "lock",
  "composer.lock": "lock", "poetry.lock": "lock", "gemfile.lock": "lock",
  ".gitignore": "git", ".gitattributes": "git", ".gitmodules": "git", ".gitkeep": "git",
  dockerfile: "docker", ".dockerignore": "docker", "docker-compose.yml": "docker", "docker-compose.yaml": "docker", "compose.yaml": "docker",
  makefile: "make", "cmakelists.txt": "make", gnumakefile: "make",
  "go.mod": "go", "tsconfig.json": "ts", "jsconfig.json": "js", gemfile: "rb", rakefile: "rb",
  license: "license", "license.md": "license", "license.txt": "license", copying: "license",
  ".editorconfig": "config", ".prettierrc": "config", ".eslintrc": "config", ".npmignore": "config", ".nvmrc": "config",
};

const byExt: Record<string, string> = {
  tsx: "react", jsx: "react",
  ts: "ts", mts: "ts", cts: "ts",
  js: "js", mjs: "js", cjs: "js",
  json: "json", jsonc: "json", json5: "json", webmanifest: "json",
  html: "html", htm: "html",
  xml: "xml", plist: "xml", csproj: "xml", xaml: "xml", vcxproj: "xml", resx: "xml",
  css: "css", scss: "sass", sass: "sass", less: "sass",
  md: "md", markdown: "md", mdx: "md",
  py: "py", pyw: "py", pyi: "py", ipynb: "py",
  go: "go", rs: "rs",
  c: "c", h: "c", cc: "cpp", cpp: "cpp", cxx: "cpp", hpp: "cpp", hh: "cpp", hxx: "cpp", ino: "cpp", mm: "cpp", m: "c",
  cs: "cs", java: "java", class: "java", jar: "java", kt: "kt", kts: "kt", swift: "swift",
  rb: "rb", php: "php", lua: "lua",
  sh: "shell", bash: "shell", zsh: "shell", fish: "shell", bat: "shell", cmd: "shell", ps1: "ps", psm1: "ps", psd1: "ps",
  yml: "config", yaml: "config", toml: "config", ini: "config", cfg: "config", conf: "config", properties: "config", env: "config",
  png: "image", jpg: "image", jpeg: "image", gif: "image", webp: "image", bmp: "image", ico: "image", avif: "image", svg: "image", tif: "image", tiff: "image",
  wav: "audio", mp3: "audio", flac: "audio", ogg: "audio", m4a: "audio", aif: "audio", aiff: "audio", opus: "audio", mid: "audio", midi: "audio",
  mp4: "video", mov: "video", webm: "video", mkv: "video", avi: "video",
  ttf: "font", otf: "font", woff: "font", woff2: "font",
  zip: "archive", tar: "archive", gz: "archive", tgz: "archive", "7z": "archive", rar: "archive", xz: "archive", bz2: "archive",
  pdf: "pdf", txt: "text", log: "text", csv: "text", tsv: "text", rtf: "text",
  lock: "lock",
  cmake: "make", mk: "make",
  sql: "db", db: "db", sqlite: "db", sqlite3: "db",
  vue: "vue", svelte: "svelte",
  exe: "binary", dll: "binary", so: "binary", dylib: "binary", msi: "binary", bin: "binary", o: "binary", obj: "binary", lib: "binary", a: "binary",
  vst3: "plugin", clap: "plugin", vst: "plugin", component: "plugin", aaxplugin: "plugin",
  wasm: "wasm",
};

/** The kind of icon a file gets, from its name. */
export function iconKind(name: string): string {
  const n = name.toLowerCase();
  if (byName[n]) return byName[n];
  if (n.startsWith("readme")) return "readme";
  if (n.startsWith(".env")) return "config";
  if (n.startsWith("dockerfile")) return "docker";
  const dot = n.lastIndexOf(".");
  return (dot >= 0 && byExt[n.slice(dot + 1)]) || "file";
}

/** The icon for a file, from its name. */
export function FileIcon({ name, size = 16 }: { name: string; size?: number }) {
  return <svg className="ficon" width={size} height={size} viewBox="0 0 16 16" aria-hidden>{glyphs[iconKind(name)] ?? glyphs.file}</svg>;
}

/** A folder, open or closed. */
export function FolderIcon({ open, size = 16 }: { open: boolean; size?: number }) {
  return <svg className="ficon" width={size} height={size} viewBox="0 0 16 16" aria-hidden>
    {open ? <>
      <path fill="#a8a39c" d="M1.5 4A1.5 1.5 0 0 1 3 2.5h3.2l1.6 1.6H12a1.5 1.5 0 0 1 1.5 1.5v.9H4.6a1.5 1.5 0 0 0-1.4 1L1.5 12.3Z" />
      <path fill="#e7e3dd" d="M3.3 7.5a1.5 1.5 0 0 1 1.4-1H14a1 1 0 0 1 .95 1.3l-1.5 4.7A1.5 1.5 0 0 1 12 13.5H2.4a.8.8 0 0 1-.76-1.05Z" />
    </> : <path fill="#d6d2cc" d="M1.5 4A1.5 1.5 0 0 1 3 2.5h3.2l1.6 1.6H13a1.5 1.5 0 0 1 1.5 1.5V12a1.5 1.5 0 0 1-1.5 1.5H3A1.5 1.5 0 0 1 1.5 12Z" />}
  </svg>;
}
