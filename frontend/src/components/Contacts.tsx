// The Contacts page: the people the agent knows, with their email addresses
// and a few words about each. The user keeps them here, and the agent adds
// people it is told about in a chat.
import { useEffect, useState } from "react";
import { createPortal } from "react-dom";
import type { Contact } from "../lib/types";
import { api, errText, on } from "../lib/api";
import { GlowCard } from "./Glow";
import { IEdit, IPeople, IPlus, ISearch, ITrash, IWarn } from "./Icons";
import { Confirm } from "./Popover";

const blank: Contact = { id: "", name: "", emails: [], bio: "", created: "" };

export function ContactsPage({ onError }: { onError: (m: string) => void }) {
  const [list, setList] = useState<Contact[] | null>(null);
  const [draft, setDraft] = useState<Contact | null>(null);
  const [confirm, setConfirm] = useState<Contact | null>(null);
  const [query, setQuery] = useState("");
  useEffect(() => {
    const load = () => api.contacts().then((l) => setList(l ?? [])).catch((e) => onError(errText(e)));
    load();
    return on("contacts", load); // the agent saved someone
  }, [onError]);
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  const shown = (list ?? []).filter((c) => { const all = [c.name, c.bio, ...(c.emails ?? [])].join(" ").toLowerCase(); return words.every((w) => all.includes(w)); });
  return (
    <div className="scroll">
      <div className="page fade-in" style={{ maxWidth: 880 }}>
        <div className="page-head">
          <div>
            <h1>Contacts</h1>
            <p>The people your agent knows. Say “email it to Stefan” and it finds the address here. It also reads who they are, so “send it to my landlord” works too.</p>
          </div>
          <button className="btn primary" onClick={() => setDraft(blank)}><IPlus size={16} /> New contact</button>
        </div>
        {(list?.length ?? 0) > 7 && <label className="contact-search"><ISearch size={16} /><input value={query} placeholder="Search contacts" aria-label="Search contacts" onChange={(e) => setQuery(e.target.value)} /></label>}
        {list?.length === 0 && (
          <div className="empty-state">
            <IPeople size={34} />
            <h3>No contacts yet</h3>
            <div>Add someone here, or tell the agent: “Maya is my plumber, her email is maya@example.com.”</div>
          </div>
        )}
        {!!list?.length && <div className="section">
          {shown.map((c) => (
            <GlowCard key={c.id} className="sched-row">
              <div className="contact-face" aria-hidden="true">{[...c.name.trim()][0]?.toUpperCase()}</div>
              <div className="sched-main">
                <div className="sched-title">{c.name}</div>
                {c.bio && <div className="skill-when">{c.bio}</div>}
                <div className="sched-meta">{c.emails?.length ? c.emails.join(", ") : "No email address"}{c.auto && <><span className="dot-sep">·</span>Added by the agent</>}</div>
              </div>
              <div className="sched-actions">
                <button className="icon-btn" title="Edit" aria-label={`Edit ${c.name}`} onClick={() => setDraft(c)}><IEdit size={16} /></button>
                <button className="icon-btn" title="Delete" aria-label={`Delete ${c.name}`} onClick={() => setConfirm(c)}><ITrash size={16} /></button>
              </div>
            </GlowCard>
          ))}
          {!shown.length && <div className="muted">Nobody matches that.</div>}
        </div>}
      </div>
      {draft && <ContactEditor start={draft} onClose={() => setDraft(null)} onSaved={setList} />}
      {confirm && <Confirm title="Delete this contact?" body={<>The agent forgets <b>{confirm.name}</b> and their email address. Your chats stay as they are.</>}
        onCancel={() => setConfirm(null)}
        onConfirm={() => { api.deleteContact(confirm.id).then((l) => setList(l ?? [])).catch((e) => onError(errText(e))); setConfirm(null); }} />}
    </div>
  );
}

function ContactEditor({ start, onClose, onSaved }: { start: Contact; onClose: () => void; onSaved: (list: Contact[]) => void }) {
  const [name, setName] = useState(start.name);
  const [emails, setEmails] = useState((start.emails ?? []).join(", "));
  const [bio, setBio] = useState(start.bio ?? "");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    const key = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, [onClose]);
  const save = async () => {
    setError("");
    setBusy(true);
    try {
      const { created: _, ...rest } = start;
      onSaved((await api.saveContact({ ...rest, name, bio, emails: emails.split(/[\s,;]+/).filter(Boolean) })) ?? []);
      onClose();
    } catch (e) { setError(errText(e)); setBusy(false); }
  };
  return createPortal(
    // Clicking beside it doesn't close it: what was written would be lost.
    <div className="modal-backdrop">
      <form className="modal schedule-modal" role="dialog" aria-modal="true" aria-label={start.id ? "Edit contact" : "New contact"} onSubmit={(e) => { e.preventDefault(); if (name.trim() && !busy) save(); }}>
        <h3><IPeople size={18} /> {start.id ? "Edit contact" : "New contact"}</h3>
        <label className="field-label" htmlFor="contact-name">Name</label>
        <input id="contact-name" className="field" value={name} maxLength={80} autoFocus placeholder="e.g. Stefan Berg" onChange={(e) => setName(e.target.value)} />
        <label className="field-label" htmlFor="contact-emails">Email</label>
        <input id="contact-emails" className="field" value={emails} placeholder="stefan@example.com" onChange={(e) => setEmails(e.target.value)} />
        <div className="fine">For more than one, put a comma between them. The first is the one used.</div>
        <label className="field-label" htmlFor="contact-bio">Who they are</label>
        <textarea id="contact-bio" className="field" rows={4} value={bio} maxLength={600} placeholder="e.g. My accountant. Wants invoices as PDF. We speak German." onChange={(e) => setBio(e.target.value)} />
        {error && <div className="note" role="alert"><IWarn size={14} /> {error}</div>}
        <div className="modal-actions">
          <button type="button" className="btn ghost" onClick={onClose}>Cancel</button>
          <button className="btn primary" disabled={busy || !name.trim()}>{start.id ? "Save changes" : "Save contact"}</button>
        </div>
      </form>
    </div>,
    document.body,
  );
}
