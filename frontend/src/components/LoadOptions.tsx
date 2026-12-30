import { useEffect, useState, type CSSProperties } from "react";
import type { ModelOptions, ModelPlan, Tuning } from "../lib/types";
import { BATCHES, CACHE_BITS, IDLE_MINUTES, MIN_CONTEXT, SLIDER_STEPS, bitsName, cacheName, cacheSizes, engineName, fullLength, gigabytes, idleName, lengthAt, onOff, positionOf, shortLength } from "../lib/modelOptions";
import { api, errText } from "../lib/api";
import type { ComposerProps } from "./Composer";
import { Dialog } from "./Dialog";

const AUTO: ModelOptions = { context: 0, keyBits: 0, valueBits: 0 };

/** One of the menus: what it can be set to, and what it does in plain words. */
interface Setting {
  key: Exclude<keyof ModelOptions, "context">;
  label: string;
  about: string;
  choices: (number | string)[]; // the first one is Auto
  name: (value: any) => string;
  disabled?: boolean;
  /** What Auto picks, for a setting that isn't part of the tuning. */
  auto?: string;
  /** Strata decides this by itself, so it isn't shown with that engine. */
  byStrata?: boolean;
}

/** The Advanced model settings: what a model runs with on this computer. */
export function LoadOptions({ p, close }: { p: Pick<ComposerProps, "settings" | "modelId" | "models" | "onLoad" | "onError" | "busy">; close: () => void }) {
  const installed = p.models.filter((m) => m.installed);
  const [id, setId] = useState(installed.find((m) => m.model.id === p.modelId)?.model.id ?? installed[0].model.id);
  const [options, setOptions] = useState(p.settings.modelOptions ?? {});
  const current = options[id] ?? AUTO;
  const patch = (change: Partial<ModelOptions>) => setOptions({ ...options, [id]: { ...current, ...change } });
  const [saving, setSaving] = useState(false);
  const [about, setAbout] = useState("");

  // The app works out what the model would run with, again after each change:
  // a longer context, for one, changes what Auto picks for the rest.
  const [plan, setPlan] = useState<ModelPlan & { id: string }>();
  const chosen = JSON.stringify(current);
  useEffect(() => {
    let live = true;
    api.planModel(id, JSON.parse(chosen)).then((r) => live && setPlan({ ...r, id }), (e) => live && p.onError(errText(e)));
    return () => { live = false; };
  }, [id, chosen]);
  const now = plan?.id === id ? plan : undefined;

  const shown = now ? Math.min(current.context || now.auto.context, now.max) : 0;
  const at = now ? positionOf(shown, now.max) : 0;
  const fill = (at / SLIDER_STEPS) * 100;

  const threads = [0, ...Array.from({ length: now?.threads ?? 0 }, (_, i) => i + 1)];
  const bits = "How exactly the AI remembers the conversation, in two halves: keys and values. Fewer bits take less memory, but 4 bit can make answers worse.";
  const withStrata = now?.engine === "strata";
  const settings: Setting[] = [
    ...(now?.strata ? [{ key: "engine", label: "Engine", choices: ["", "strata", "llama"], name: engineName, auto: now.autoEngine,
      about: "The program that runs the model. Strata is made for models like this one on a graphics card, and usually faster there. It decides most settings by itself, and llama.cpp lets you change them." +
        (now.gaveUp ? " Auto leaves Strata out, because it couldn't start this model." : "") } satisfies Setting] : []),
    { key: "keyBits", label: "Key cache", choices: CACHE_BITS, name: bitsName, about: bits, byStrata: true },
    { key: "valueBits", label: "Value cache", choices: CACHE_BITS, name: bitsName, about: bits, byStrata: true },
    { key: "cacheMB", label: "Prompt cache", byStrata: true, choices: cacheSizes(now?.ram ?? 0), name: cacheName,
      about: "Memory for chats you switch away from, so the AI can pick them up again without reading them from the start." },
    { key: "threads", label: "Writing threads", byStrata: true, choices: threads, name: String,
      about: "How many of the processor's threads write the answer." + (now?.use.mtp ? " While MTP is on, the reading threads do most of this." : "") },
    { key: "batchThreads", label: "Reading threads", byStrata: true, choices: threads, name: String,
      about: "How many of the processor's threads read your messages and files before the answer starts." },
    { key: "batch", label: "Batch size", byStrata: true, choices: BATCHES, name: fullLength,
      about: "How many tokens are read at a time. A bigger batch can read faster, but takes more memory." },
    { key: "gpu", label: "Graphics card", byStrata: true, choices: ["", "on", "off"], name: onOff,
      about: now?.card ? `Runs as much of the model as fits on your ${now.card}.` + (now.vram > 0 && now.vram < 4 * 2 ** 30 ? " Auto leaves it out, because a card with less than 4 GB slows most models down." : "")
        : "Runs as much of the model as fits on a graphics card. OpenClose didn't find a separate one in this computer." },
    { key: "mtp", label: "MTP", choices: ["", "off"], name: onOff, disabled: now && !now.hasMTP,
      about: "Guesses the next words, so answers are written faster. It comes inside the model or as a small file beside it, sometimes called a draft." + (now && !now.hasMTP ? " This model doesn't have one." : "") },
    { key: "idleMinutes", label: "Unload when idle", choices: IDLE_MINUTES, name: idleName,
      about: "Frees the model's memory after a while without use. Your next message then waits for it to load and read the chat again." },
  ];
  // Explains whatever the mouse is over or the keyboard is on.
  const explain = (text: string) => ({ onMouseEnter: () => setAbout(text), onMouseLeave: () => setAbout(""), onFocus: () => setAbout(text), onBlur: () => setAbout("") });

  const menu = ({ key, label, about, choices, name, disabled, auto }: Setting) => {
    const value = current[key] || choices[0];
    const all = choices.includes(value) ? choices : [...choices, value];
    return <label key={key} {...explain(about)}>{label}
      <select className="field" value={value} disabled={!now || disabled}
        onChange={(e) => patch({ [key]: typeof value === "number" ? Number(e.target.value) : e.target.value })}>
        {all.map((v) => <option key={v} value={v}>{v ? name(v) : disabled ? "None" : now ? `Auto (${name(auto ?? now.auto[key as keyof Tuning])})` : "Auto"}</option>)}
      </select></label>;
  };

  return <Dialog title="Advanced model settings" close={close}>
    <label>Model<select className="field" value={id} onChange={(e) => setId(e.target.value)}>
      {installed.map(({ model }) => <option key={model.id} value={model.id}>{model.realName || model.title}</option>)}
    </select></label>
    <div className="ctx-field" {...explain("How much the AI can keep in mind at once, counted in tokens. A token is a word or a piece of one.")}>
      <div className="ctx-head">
        <label htmlFor="ctx-slider">Context length</label>
        <span className="ctx-value">
          {current.context > 0 && now && <button className="ctx-auto" onClick={() => patch({ context: 0 })}>Use Auto</button>}
          {!now ? "…" : current.context ? fullLength(shown) : `Auto · ${fullLength(shown)}`}
        </span>
      </div>
      {/* In Auto the thumb shows what Auto picks, in grey; moving it sets a length. */}
      <input id="ctx-slider" type="range" className={`slider ${current.context ? "" : "auto"}`} disabled={!now}
        min={0} max={SLIDER_STEPS} step={1} value={at} style={{ "--fill": `${fill}%` } as CSSProperties}
        aria-valuetext={now ? (current.context ? fullLength(shown) : `Auto, ${fullLength(shown)}`) : "Loading"}
        onChange={(e) => now && patch({ context: lengthAt(Number(e.target.value), now.max) })} />
      <div className="ctx-scale" aria-hidden="true"><span>{shortLength(MIN_CONTEXT)}</span><span>{now ? shortLength(now.max) : ""}</span></div>
    </div>
    <div className="field-grid">{settings.filter((s) => !(withStrata && s.byStrata)).map(menu)}</div>
    <p className="options-about">{about || "Auto fits each setting to this computer, the model and your other choices. Point at a setting to see what it does."}</p>
    <p className="options-memory">{now && <Memory plan={now} />}</p>
    {p.busy && <p>A reply is being written, so this loads as soon as it is finished.</p>}
    <div className="modal-actions">
      <button className="btn ghost" onClick={() => setOptions({ ...options, [id]: AUTO })}>Reset to Auto</button>
      <button disabled={saving} className="btn primary" onClick={async () => {
        setSaving(true);
        try { await p.onLoad(id, options); close(); } catch (e) { p.onError(errText(e)); setSaving(false); }
      }}>Save and load</button>
    </div>
  </Dialog>;
}

/** How much memory the settings take, and a warning when it's too much. */
function Memory({ plan: { use, ram, vram, engine } }: { plan: ModelPlan }) {
  if (engine === "strata") return <>Strata divides the model between your graphics card ({gigabytes(vram)}) and memory ({gigabytes(ram)}) by itself.</>;
  if (use.tight) return <b>This needs about {gigabytes(use.memory)}, more memory than this computer can spare. It may be very slow or fail to load. A shorter context or fewer cache bits take less.</b>;
  const cache = use.cacheMB > 0 ? `, and the prompt cache up to ${cacheName(use.cacheMB)} more` : "";
  return use.gpu && vram > 0
    ? <>Takes about {gigabytes(use.memory)}{cache}. This computer has {gigabytes(ram)} of memory, and {gigabytes(vram)} on its graphics card.</>
    : <>Takes about {gigabytes(use.memory)} of this computer's {gigabytes(ram)} of memory{cache}.</>;
}
