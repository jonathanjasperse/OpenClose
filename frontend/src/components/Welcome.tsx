import { useState } from "react";
import type { DownloadProgress, Hardware, ModelInfo } from "../lib/types";
import { eta, gb, memGB, speed, size } from "../lib/format";
import { GlowCard } from "./Glow";
import { IBrain, IDownload, IEye, IPlus, IWarn } from "./Icons";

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
  const amount = p && p.total < 1e9 ? size : gb;
  return (
    <div>
      <div className={`progress ${pct === 0 ? "indeterminate" : ""}`}><div style={{ width: pct ? `${pct}%` : undefined }} /></div>
      <div className="dl-meta">
        <span>{pct ? `${amount(p!.done)} of ${amount(p!.total)}` : "Starting download…"}</span>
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

/** The model recommended for coding and research wherever it runs well
 *  (CodingPick in internal/catalog). */
const CODING_PICK = "qwen4-35b-a3b";

/** Says why a smaller model is the pick for coding and research here. */
function smallerPick(models: ModelInfo[], options: ModelInfo[], hw: Hardware): string {
  const first = models.find((m) => m.model.id === CODING_PICK);
  const instead = options.find((m) => m.forCoding);
  if (!first || !instead || first.forCoding) return "";
  const why = !first.fits ? `it needs about 48 GB of memory${hw.unifiedMemory ? "" : ", or 32 GB and a graphics card with 12 GB"}`
    : !first.enoughDisk ? `it needs ${gb(first.size)} of free disk space`
    : "it would reply slowly on this computer";
  return `For coding and research our first choice is ${first.model.title}, but ${why}. ${instead.model.title} is the best fit here.`;
}

/** What a model is picked for on this computer, if it is. */
export function pickName(m: ModelInfo): string {
  if (m.recommended && m.forCoding) return "Best choice";
  return m.recommended ? "Everyday chats" : m.forCoding ? "Coding and research" : "";
}

/** What a model's download adds on a computer where Strata helps. */
export const withStrata = (bytes: number) =>
  `Comes with Strata, an engine that is faster on your graphics card: ${gb(bytes)} more, most of it when the model first starts.`;

/** One model card with download controls. */
export function ModelCard({
  m, progress, onDownload, onCancel, big,
}: {
  m: ModelInfo; progress?: DownloadProgress; onDownload: () => void; onCancel: () => void; big?: boolean;
}) {
  const downloading = m.downloading || progress?.state === "downloading";
  const pick = pickName(m);
  return (
    <GlowCard className={`model-card ${pick ? "recommended" : ""}`}>
      <div className="top">
        {pick ? <span className="label best">{pick}</span> : <span className="label">{m.model.tier <= 2 ? "Lightest" : m.model.tier >= 7 ? "Most capable" : "Balanced"}</span>}
        <Power tier={m.model.tier} />
      </div>
      <div>
        <h3 style={big ? undefined : { fontSize: 18 }}>
          {m.model.title}
        </h3>
        <div className="real">By {m.model.maker}</div>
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
      {m.strata && !m.installed && <div className="tile-offer">{withStrata(m.strata)}</div>}
      {m.note && <div className="note"><IWarn size={14} /> {m.note}</div>}
      {m.installed ? (
        <span className="pill green" style={{ alignSelf: "flex-start" }}>Installed</span>
      ) : downloading ? (
        <div>
          <DownloadBar p={progress} />
          <button className="btn ghost small" style={{ marginTop: 8 }} onClick={onCancel}>Cancel</button>
        </div>
      ) : (
        <button className={`btn block ${pick ? "primary" : ""}`} onClick={onDownload} disabled={!m.enoughDisk}>
          <IDownload size={16} /> Download
        </button>
      )}
      {progress?.state === "error" && <div className="note"><IWarn size={14} /> {progress.error}</div>}
    </GlowCard>
  );
}

/** First run: no model yet. Shows three choices, lightest to most capable, and
 *  a way to use a model file that is already on the computer. */
export function Welcome({
  options, models, hardware, downloads, onDownload, onCancel, onSeeAll, onAddOwn, onServices,
}: {
  options: ModelInfo[]; models: ModelInfo[]; hardware: Hardware; downloads: Record<string, DownloadProgress>;
  onDownload: (id: string) => void; onCancel: (id: string) => void; onSeeAll: () => void;
  onAddOwn: () => Promise<void>;
  /** Opens the setting for models that run on a server or at a service. */
  onServices: () => void;
}) {
  const [adding, setAdding] = useState(false);
  const smaller = smallerPick(models, options, hardware);
  return (
    <div className="scroll welcome-scroll">
      <div className="welcome fade-in">
        <div className="welcome-head">
          <h1>Choose your first AI model</h1>
          <p>It runs on this computer, so your chats stay here. You can add more or switch at any time.</p>
          {hardware.summary && <div className="hw-line">Your computer: {hardwareLine(hardware)}</div>}
        </div>
        <div className="model-grid">
          {options.map((m) => (
            <ModelCard key={m.model.id} m={m} big progress={downloads[m.model.id]}
              onDownload={() => onDownload(m.model.id)} onCancel={() => onCancel(m.model.id)} />
          ))}
        </div>
        {smaller && <p className="welcome-note">{smaller}</p>}
        <GlowCard className="own-file">
          <div>
            <h3>Use a model file from your computer</h3>
            <div className="desc">Already have an AI model? Choose its .gguf file and start. Nothing is copied or uploaded.</div>
          </div>
          <button className="btn" disabled={adding} onClick={async () => {
            setAdding(true);
            try { await onAddOwn(); } finally { setAdding(false); }
          }}><IPlus size={16} /> {adding ? "Choosing…" : "Choose a file…"}</button>
        </GlowCard>
        <div className="welcome-all"><button className="btn ghost" onClick={onSeeAll}>See all models</button><button className="btn ghost" onClick={onServices}>Use a server or online service instead</button></div>
      </div>
    </div>
  );
}
