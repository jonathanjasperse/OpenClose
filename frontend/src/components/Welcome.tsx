import type { DownloadProgress, Hardware, ModelInfo } from "../lib/types";
import { eta, gb, memGB, speed } from "../lib/format";
import { GlowCard } from "./Glow";
import { IBrain, IDownload, IEye, IWarn } from "./Icons";

/** The power meter: how capable a model is, out of 8. */
export function Power({ tier }: { tier: number }) {
  return (
    <div className="power" aria-label={`Capability ${tier} of 8`}>
      {Array.from({ length: 8 }, (_, i) => <i key={i} className={i < tier ? "on" : ""} />)}
    </div>
  );
}

export function DownloadBar({ p }: { p?: DownloadProgress }) {
  const pct = p && p.total > 0 ? (p.done / p.total) * 100 : 0;
  return (
    <div>
      <div className={`progress ${pct === 0 ? "indeterminate" : ""}`}><div style={{ width: pct ? `${pct}%` : undefined }} /></div>
      <div className="dl-meta">
        <span>{pct ? `${gb(p!.done)} of ${gb(p!.total)}` : "Starting download…"}</span>
        <span>{p ? [speed(p.bytesPerSec), eta(p.eta)].filter(Boolean).join(" · ") : ""}</span>
      </div>
    </div>
  );
}

export function hardwareLine(hw: Hardware): string {
  const parts: string[] = [];
  if (hw.cpuName) parts.push(hw.cpuName.replace(/\s+\d+-Core Processor/i, ""));
  if (hw.ram) parts.push(`${memGB(hw.ram)} ${hw.unifiedMemory ? "unified memory" : "memory"}`);
  const g = (hw.gpus ?? []).filter((x) => x.discrete).sort((a, b) => b.vram - a.vram)[0];
  if (g && !hw.unifiedMemory) parts.push(`${g.name} (${memGB(g.vram)})`);
  return parts.join(" · ");
}

/** One model card with download controls. */
export function ModelCard({
  m, progress, onDownload, onCancel, big,
}: {
  m: ModelInfo; progress?: DownloadProgress; onDownload: () => void; onCancel: () => void; big?: boolean;
}) {
  const downloading = m.downloading || progress?.state === "downloading";
  return (
    <GlowCard className={`model-card ${m.recommended ? "recommended" : ""}`}>
      <div className="top">
        {m.recommended ? <span className="label best">Best choice</span> : <span className="label">{m.model.tier <= 2 ? "Lightest" : m.model.tier >= 7 ? "Most capable" : "Balanced"}</span>}
        <Power tier={m.model.tier} />
      </div>
      <div>
        <h3 style={big ? undefined : { fontSize: 18 }}>
          {m.model.title}
          {m.model.level && <span className="level">({m.model.level})</span>}
        </h3>
        <div className="real">{m.model.realName} by {m.model.maker}</div>
      </div>
      <div className="desc">{m.model.description}</div>
      <div className="facts">
        <div className="fact"><div className="k">Download</div><div className="v">{gb(m.size)}</div></div>
        <div className="fact"><div className="k">On this computer</div><div className="v">{m.fits ? m.speedLabel : "Too big"}</div></div>
      </div>
      <div className="tags">
        {m.model.vision && <span className="pill"><IEye size={13} /> Sees pictures</span>}
        {m.model.thinks && <span className="pill"><IBrain size={13} /> Thinks step by step</span>}
      </div>
      {m.note && <div className="note"><IWarn size={14} /> {m.note}</div>}
      {m.installed ? (
        <span className="pill green" style={{ alignSelf: "flex-start" }}>Installed</span>
      ) : downloading ? (
        <div>
          <DownloadBar p={progress} />
          <button className="btn ghost small" style={{ marginTop: 8 }} onClick={onCancel}>Cancel</button>
        </div>
      ) : (
        <button className={`btn block ${m.recommended ? "primary" : ""}`} onClick={onDownload} disabled={!m.enoughDisk}>
          <IDownload size={16} /> Download
        </button>
      )}
      {progress?.state === "error" && <div className="note"><IWarn size={14} /> {progress.error}</div>}
    </GlowCard>
  );
}

/** First run: no model yet. Shows three choices, lightest to most capable. */
export function Welcome({
  options, hardware, downloads, onDownload, onCancel, onSeeAll,
}: {
  options: ModelInfo[]; hardware: Hardware; downloads: Record<string, DownloadProgress>;
  onDownload: (id: string) => void; onCancel: (id: string) => void; onSeeAll: () => void;
}) {
  return (
    <div className="scroll welcome-scroll">
      <div className="welcome fade-in">
        <div className="welcome-head">
          {hardware.summary && <div className="hw-line">Your computer: {hardwareLine(hardware)}</div>}
        </div>
        <div className="model-grid">
          {options.map((m) => (
            <ModelCard key={m.model.id} m={m} big progress={downloads[m.model.id]}
              onDownload={() => onDownload(m.model.id)} onCancel={() => onCancel(m.model.id)} />
          ))}
        </div>
        <div style={{ textAlign: "center", marginTop: 22 }}>
          <button className="btn ghost" onClick={onSeeAll}>See all models</button>
        </div>
      </div>
    </div>
  );
}
