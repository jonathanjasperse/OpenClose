// The Skills page: instructions for kinds of task, which the AI picks up when
// a message calls for them. The user writes them here, or has the AI do it,
// and reads what the AI suggests before it is used.
import { useEffect, useMemo, useState } from "react";
import { createPortal } from "react-dom";
import type { Settings, Skill, SkillText } from "../lib/types";
import { api, errText } from "../lib/api";
import { when } from "../lib/format";
import { lineDiff } from "../lib/linediff";
import { GlowCard, Toggle } from "./Glow";
import { IBook, IEdit, IPlus, ITrash, IWarn } from "./Icons";
import { Confirm } from "./Popover";

type Draft = { id: string; name: string; when: string; text: string; for: "" | "chat" | "coding" };
const blank: Draft = { id: "", name: "", when: "", text: "", for: "" };

/** Places to start from, for someone who has never written one. */
const EXAMPLES: Draft[] = [
  { ...blank, name: "Meeting notes", when: "The user asks for notes or a summary of a meeting.", text: "- Start with the decisions that were made.\n- Then list who does what, and by when.\n- End with questions that are still open.\n- Keep it to one page, in plain words." },
  { ...blank, name: "Friendly emails", when: "The user wants an email written or answered.", text: "- Keep it under 150 words.\n- Be warm but to the point.\n- Say what I need from the reader in the first two sentences.\n- Leave out empty phrases like \"I hope this email finds you well\"." },
  { ...blank, name: "Explain simply", when: "The user asks what something is or how it works.", text: "- Explain it as you would to a curious twelve-year-old.\n- Use one everyday comparison.\n- End with one sentence that sums it up." },
  { ...blank, name: "Code review", when: "The user asks for a review of code or changes.", for: "coding", text: "- Look for real bugs first, then for missing tests.\n- Give the file and line for each point.\n- Say how serious each one is.\n- Don't change anything unless I ask." },
];

const uses = { "": "Chats and coding", chat: "Chats only", coding: "Coding only" };

export function SkillsPage({ skills, settings, onSettings, onSkills, onError }: {
  skills: Skill[]; settings: Settings; onSettings: (s: Settings) => void; onSkills: (list: Skill[]) => void; onError: (m: string) => void;
}) {
  const [draft, setDraft] = useState<Draft | null>(null);
  const [confirm, setConfirm] = useState<Skill | null>(null);
  const act = (p: Promise<Skill[]>) => p.then(onSkills).catch((e) => onError(errText(e)));
  const waiting = skills.filter((k) => k.new || k.draft);
  const mine = skills.filter((k) => !k.new);
  const edit = (k: Skill) => setDraft({ id: k.id, name: k.name, when: k.when, text: k.text, for: k.for ?? "" });
  return (
    <div className="scroll">
      <div className="page fade-in" style={{ maxWidth: 880 }}>
        <div className="page-head">
          <div>
            <h1>Skills</h1>
            <p>Teach the AI how you want a kind of task done. It uses the right skill by itself, or you can choose one with the + button in the message box.</p>
          </div>
          <button className="btn primary" onClick={() => setDraft(blank)}><IPlus size={16} /> New skill</button>
        </div>

        {waiting.length > 0 && (
          <div className="section">
            <span className="label">Suggested by the AI</span>
            {waiting.map((k) => <Suggestion key={k.id} k={k} answer={(yes) => act(api.answerSkill(k.id, yes))} />)}
          </div>
        )}

        {mine.length === 0 ? (
          <div className="empty-state">
            <IBook size={34} />
            <h3>No skills yet</h3>
            <div>Write one yourself, start from an example, or tell the AI in a chat: “Make a skill for my weekly report.”</div>
            <div className="chip-row skill-examples">
              {EXAMPLES.map((e) => <button key={e.name} className="chip" onClick={() => setDraft(e)}>{e.name}</button>)}
            </div>
          </div>
        ) : (
          <div className="section">
            <span className="label">Your skills</span>
            {mine.map((k) => (
              <GlowCard key={k.id} className={`sched-row ${k.off ? "off" : ""}`}>
                <div className="sched-main">
                  <div className="sched-title">{k.name}</div>
                  <div className="skill-when">{k.when}</div>
                  <div className="sched-meta">
                    {uses[k.for ?? ""]}
                    <span className="dot-sep">·</span>{k.uses ? `Used ${k.uses === 1 ? "once" : `${k.uses} times`}` : "Not used yet"}
                    {k.auto && <><span className="dot-sep">·</span>Written by the AI</>}
                  </div>
                </div>
                <div className="sched-actions">
                  <button className="icon-btn" title="Edit" aria-label={`Edit ${k.name}`} onClick={() => edit(k)}><IEdit size={16} /></button>
                  <button className="icon-btn" title="Delete" aria-label={`Delete ${k.name}`} onClick={() => setConfirm(k)}><ITrash size={16} /></button>
                  <Toggle on={!k.off} onChange={(v) => act(api.switchSkill(k.id, v))} label={`Use ${k.name}`} />
                </div>
              </GlowCard>
            ))}
          </div>
        )}

        <div className="section">
          <div className="card">
            <div className="setting">
              <div><div className="t">Let the AI write skills</div><div className="d">When you explain or correct how you want something done in a chat, the AI can save that as a skill, or improve the one it used, once the chat has gone quiet. It learns only from what you typed yourself. Anything it writes while files, web pages or project folders are involved waits above until you have read it. Every earlier version is kept, so you can go back.</div></div>
              <Toggle on={!settings.noAutoSkills} onChange={(v) => onSettings({ ...settings, noAutoSkills: !v })} label="Let the AI write skills" />
            </div>
          </div>
        </div>
      </div>
      {draft && <SkillEditor start={draft} skill={skills.find((k) => k.id === draft.id)} onClose={() => setDraft(null)} onSkills={onSkills} />}
      {confirm && (
        <Confirm title="Delete this skill?" body={<>The AI won't use “{confirm.name}” any more. Its earlier versions are deleted too.</>}
          onCancel={() => setConfirm(null)}
          onConfirm={() => { act(api.deleteSkill(confirm.id)); setConfirm(null); }} />
      )}
    </div>
  );
}

/** What the AI would like to add or change, in full, to read first. */
function Suggestion({ k, answer }: { k: Skill; answer: (yes: boolean) => void }) {
  const next = k.draft ?? k;
  return (
    <div className="card skill-new">
      <div className="t">{k.new ? `New skill: ${next.name}` : `A change to ${k.name}`}</div>
      {!k.new && next.name !== k.name && <div className="skill-when">New name: {next.name}</div>}
      <div className="skill-when">{next.when}</div>
      <SkillLines now={k.new ? "" : k.text} next={next.text} />
      <div className="modal-actions">
        <button className="btn ghost" onClick={() => answer(false)}>Don't use it</button>
        <button className="btn primary" onClick={() => answer(true)}>{k.new ? "Use this skill" : "Make the change"}</button>
      </div>
    </div>
  );
}

function SkillLines({ now, next }: { now: string; next: string }) {
  const lines = useMemo(() => lineDiff(now, next), [now, next]);
  if (!now) return <div className="skill-text">{next}</div>;
  return (
    <div className="skill-text">
      {lines.map((l, i) => <div key={i} className={l.kind}>
        {l.kind === "add" && <span className="sr-only">Added: </span>}{l.kind === "del" && <span className="sr-only">Removed: </span>}{l.text || " "}
      </div>)}
    </div>
  );
}

function SkillEditor({ start, skill, onClose, onSkills }: {
  start: Draft; skill?: Skill; onClose: () => void; onSkills: (list: Skill[]) => void;
}) {
  const [d, setD] = useState(start);
  const [wish, setWish] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState<"" | "saving" | "writing">("");
  const [versions, setVersions] = useState(false);
  const written = !!(d.name || d.when || d.text);

  useEffect(() => {
    const key = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, [onClose]);

  const save = async () => {
    setError("");
    setBusy("saving");
    try {
      onSkills(await api.saveSkill(d.id, d.name, d.when, d.text, d.for));
      onClose();
    } catch (e) { setError(errText(e)); setBusy(""); }
  };
  const write = async () => {
    setError("");
    setBusy("writing");
    try {
      const t: SkillText = await api.draftSkill(d.name, d.when, d.text, wish);
      setD((was) => ({ ...was, name: t.name, when: t.when, text: t.text }));
      setWish("");
    } catch (e) { setError(errText(e)); }
    setBusy("");
  };
  const show = (t: SkillText) => { setD((was) => ({ ...was, name: t.name, when: t.when, text: t.text })); setVersions(false); };

  return createPortal(
    // Clicking beside it doesn't close it: what was written would be lost.
    <div className="modal-backdrop">
      <div className="modal schedule-modal skill-modal" role="dialog" aria-modal="true" aria-label={d.id ? "Edit skill" : "New skill"}>
        <h3><IBook size={18} /> {d.id ? "Edit skill" : "New skill"}</h3>

        <form className="skill-wish" onSubmit={(e) => { e.preventDefault(); if (wish.trim() && !busy) write(); }}>
          <input className="field" value={wish} disabled={!!busy} autoFocus={!written} maxLength={2000} onChange={(e) => setWish(e.target.value)}
            aria-label="Ask the AI to write it" placeholder={written ? "Ask the AI to change it, e.g. make it shorter" : "Ask the AI to write it, e.g. my weekly sales report"} />
          <button className="btn" disabled={!wish.trim() || !!busy}>{busy === "writing" ? "Writing…" : written ? "Change it" : "Write it"}</button>
        </form>

        <label className="field-label" htmlFor="skill-name">Name</label>
        <input id="skill-name" className="field" value={d.name} maxLength={60} placeholder="e.g. Weekly report" onChange={(e) => setD({ ...d, name: e.target.value })} />

        <label className="field-label" htmlFor="skill-when">When to use it</label>
        <input id="skill-when" className="field" value={d.when} maxLength={240} placeholder="e.g. The user asks for the weekly sales report." onChange={(e) => setD({ ...d, when: e.target.value })} />

        <label className="field-label" htmlFor="skill-text">What the AI should do</label>
        <textarea id="skill-text" className="field" rows={8} value={d.text} maxLength={8000} placeholder={"One instruction per line, e.g.\n- Start with the total.\n- Compare it with last week."} onChange={(e) => setD({ ...d, text: e.target.value })} />

        <label className="field-label">Where</label>
        <div className="seg">
          {(["", "chat", "coding"] as const).map((v) => <button key={v} className={d.for === v ? "on" : ""} aria-pressed={d.for === v} onClick={() => setD({ ...d, for: v })}>{uses[v]}</button>)}
        </div>

        {!!skill?.earlier?.length && (
          <div className="skill-versions">
            <button className="btn ghost small" aria-expanded={versions} onClick={() => setVersions(!versions)}>{versions ? "Hide earlier versions" : `Earlier versions (${skill.earlier.length})`}</button>
            {versions && skill.earlier.map((v, i) => (
              <div className="project-row" key={i}>
                <span className="memory-text">{v.text.split("\n")[0].slice(0, 90)}<small>{when(v.saved)}{v.auto ? " · Written by the AI" : ""}</small></span>
                <button className="btn small" onClick={() => show(v)}>Bring back</button>
              </div>
            ))}
          </div>
        )}
        {error && <div className="note" role="alert"><IWarn size={14} /> {error}</div>}

        <div className="modal-actions">
          <button className="btn ghost" onClick={onClose}>Cancel</button>
          <button className="btn primary" onClick={save} disabled={!!busy || !d.name.trim() || !d.when.trim() || !d.text.trim()}>{d.id ? "Save changes" : "Save skill"}</button>
        </div>
      </div>
    </div>,
    document.body,
  );
}
