export function gb(bytes: number, digits = 1): string {
  if (!bytes) return "0 GB";
  const v = bytes / 1e9;
  return (v >= 10 ? v.toFixed(0) : v.toFixed(digits)) + " GB";
}

export function size(bytes: number): string {
  if (bytes < 1024) return bytes + " B";
  if (bytes < 1024 * 1024) return Math.round(bytes / 1024) + " KB";
  if (bytes < 1e9) return (bytes / 1048576).toFixed(1) + " MB";
  return (bytes / 1e9).toFixed(1) + " GB";
}

export function memGB(bytes: number): string {
  return Math.round(bytes / 1073741824) + " GB";
}

export function eta(seconds: number): string {
  if (!isFinite(seconds) || seconds <= 0) return "";
  if (seconds < 60) return Math.ceil(seconds) + "s left";
  if (seconds < 3600) return Math.ceil(seconds / 60) + " min left";
  return (seconds / 3600).toFixed(1) + " h left";
}

export function speed(bps: number): string {
  if (!bps) return "";
  return (bps / 1e6).toFixed(bps > 1e8 ? 0 : 1) + " MB/s";
}

export function when(iso: string): string {
  const d = new Date(iso);
  const now = new Date();
  const diff = (now.getTime() - d.getTime()) / 1000;
  if (diff < 60) return "just now";
  if (diff < 3600) return Math.floor(diff / 60) + " min ago";
  if (d.toDateString() === now.toDateString()) return d.toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
  const y = new Date(now); y.setDate(now.getDate() - 1);
  if (d.toDateString() === y.toDateString()) return "Yesterday";
  return d.toLocaleDateString([], { month: "short", day: "numeric", year: d.getFullYear() === now.getFullYear() ? undefined : "numeric" });
}

export function seconds(s: number): string {
  if (s < 1) return "a moment";
  if (s < 60) return Math.round(s) + "s";
  return Math.floor(s / 60) + "m " + Math.round(s % 60) + "s";
}
