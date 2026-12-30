// Agent mode: the strip above the message box, with Gmail and whether the
// agent stops after a reply or keeps working on a goal, and the switches in
// Settings.
import { useEffect, useState, type ReactNode } from "react";
import type { Goal, Mode, Settings } from "../lib/types";
import type { ComposerProps } from "./Composer";
import { api, errText, on } from "../lib/api";
import { goalLine } from "../lib/goal";
import { AgentEye } from "./AgentMark";
import { Dialog } from "./Dialog";
import { GlowCard, Toggle } from "./Glow";
import type { Suggestion } from "./Home";
import { IClose, IImage, IMail, IPlay, IStop, ITarget, IWarn } from "./Icons";
import { Confirm, Picker, type Choice } from "./Popover";

const APP_PASSWORDS = "https://myaccount.google.com/apppasswords";

/** The address emails are sent from, "" when Gmail isn't connected and
 *  undefined while that isn't known yet. */
export function useGmail(): string | undefined {
  const [gmail, setGmail] = useState<string>();
  useEffect(() => {
    api.gmail().then(setGmail).catch(() => {});
    return on<string>("gmail", setGmail);
  }, []);
  return gmail;
}

/** Connects Gmail, or shows which address is connected. */
export function GmailDialog({ gmail, close, onError }: { gmail: string; close: () => void; onError: (m: string) => void }) {
  const [address, setAddress] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const connect = async () => {
    setError("");
    setBusy(true);
    try {
      await api.connectGmail(address, password);
      close();
    } catch (e) { setError(errText(e)); setBusy(false); }
  };
  if (gmail) {
    return <Dialog title="Gmail" close={close}>
      <p>The agent sends emails from <b>{gmail}</b>. You see each one before it goes, unless you switched that off for your contacts in Settings.</p>
      <p>Disconnecting forgets the app password on this computer. To make it useless everywhere, also delete it on Google's page.</p>
      <div className="modal-actions">
        <button className="btn ghost" onClick={() => api.openURL(APP_PASSWORDS)}>Google's page</button>
        <button className="btn" onClick={() => { api.disconnectGmail().catch((e) => onError(errText(e))); close(); }}>Disconnect</button>
        <button className="btn primary" onClick={close}>Done</button>
      </div>
    </Dialog>;
  }
  return <Dialog title="Connect Gmail" close={() => { if (!busy) close(); }}>
    <p>So the agent can send emails and files for you. Google makes a separate <b>app password</b> for this, so your normal password stays with you.</p>
    <ol className="steps">
      <li>Your Google account needs 2-Step Verification switched on.</li>
      <li>Open <button className="link" onClick={() => api.openURL(APP_PASSWORDS)}>Google's app passwords page</button>, name it OpenClose and press Create.</li>
      <li>Copy the 16 letters it shows and paste them here.</li>
    </ol>
    <form onSubmit={(e) => { e.preventDefault(); if (!busy && address.trim() && password.trim()) connect(); }}>
      <div className="two-fields">
      <label className="field-label" htmlFor="gmail-address">Gmail address</label>
      <label className="field-label" htmlFor="gmail-password">App password</label>
      <input id="gmail-address" className="field" type="email" value={address} disabled={busy} autoFocus autoComplete="off" placeholder="you@gmail.com" onChange={(e) => setAddress(e.target.value)} />
      <input id="gmail-password" className="field" type="password" value={password} disabled={busy} autoComplete="off" placeholder="16 letters" onChange={(e) => setPassword(e.target.value)} />
      </div>
      {error && <div className="note" role="alert"><IWarn size={14} /> {error}</div>}
      <p className="fine">Google lets an app password open the whole mailbox. OpenClose uses it only to send, and never reads your mail. It is kept locked on this computer, and neither the AI nor the phone can see it. Some work and school accounts don't allow app passwords.</p>
      <div className="modal-actions">
        <button type="button" className="btn ghost" disabled={busy} onClick={close}>Cancel</button>
        <button className="btn primary" disabled={busy || !address.trim() || !password.trim()}>{busy ? "Checking with Gmail…" : "Connect"}</button>
      </div>
    </form>
  </Dialog>;
}

const ways: Choice[] = [
  { value: "once", name: "Reply and stop", note: "Does what you ask, then waits for you", icon: <IStop size={13} /> },
  { value: "goal", name: "Work on a goal", note: "Goes on by itself until it is reached", icon: <ITarget size={15} /> },
];

/** Whether a goal is still being worked on, rather than reached. */
export function AgentStrip({ p }: { p: ComposerProps }) {
  const gmail = useGmail();
  const [connect, setConnect] = useState(false);
  const { mode, onMode, goal, chatId } = p;
  const pick = (way: string) => {
    onMode({ ...mode, goal: way === "goal" });
    if (way !== "goal" && goal && chatId) api.endGoal(chatId);
  };
  return <>
    <div className="project-strip agent-strip">
      <button className={`btn small ${gmail === "" ? "" : "quiet"}`} disabled={gmail === undefined} onClick={() => setConnect(true)}
        title={gmail ? `Emails are sent from ${gmail}` : "Let the agent send emails for you"}>
        <IMail size={14} />{gmail ? "Gmail" : "Connect Gmail"}
      </button>
      <span className="project-titles">{gmail || "Finds files, searches the web and sends emails"}</span>
      <Picker label="When it stops" choices={ways} value={mode.goal ? "goal" : "once"} className={mode.goal ? "set" : ""} width={278} onPick={pick} />
    </div>
    {goal && chatId && <GoalBar goal={goal} chatId={chatId} />}
    {connect && <GmailDialog gmail={gmail ?? ""} close={() => setConnect(false)} onError={p.onError} />}
  </>;
}

function GoalBar({ goal, chatId }: { goal: Goal; chatId: string }) {
  const works = goal.state === "working" || goal.state === "waiting";
  return <div className="goal-bar" role="status">
    <ITarget size={15} />
    <span className="goal-text" title={goal.text}>{goal.text}</span>
    <span className="goal-state" title={goalLine(goal)}>{goalLine(goal)}</span>
    {goal.state === "waiting" && <button className="btn small" onClick={() => api.resumeGoal(chatId)}>Look now</button>}
    {goal.state === "paused" && <button className="btn small" onClick={() => api.resumeGoal(chatId)}><IPlay size={13} /> Go on</button>}
    {works && <button className="btn small" onClick={() => api.pauseGoal(chatId)}>Pause</button>}
    <button className="icon-btn" aria-label={goal.state === "done" ? "Hide the goal" : "End the goal"} title={goal.state === "done" ? "Hide" : "End the goal. The chat stays."} onClick={() => api.endGoal(chatId)}><IClose size={14} /></button>
  </div>;
}

const IDEAS: (Suggestion & { goal?: boolean })[] = [
  { icon: <IMail size={22} />, title: "Email a file", desc: "Finds it on this computer and sends it", text: "Find the newest file in my downloads and email it to " },
  { icon: <IImage size={22} />, title: "Find pictures and links", desc: "Searches the web for you", text: "Find me pictures of and links about " },
  { icon: <ITarget size={22} />, title: "Leave it a goal", desc: "Keeps working on it while you are away", text: "Look at the web every hour and email me when ", goal: true },
];

/** The start screen of agent mode. */
export function AgentHome({ mode, onMode, onPick, children }: { mode: Mode; onMode: (m: Mode) => void; onPick: (text: string) => void; children: ReactNode }) {
  return <div className="home fade-in agent-home">
    <AgentEye size={92} />
    <h1>What should I do for you?</h1>
    <div className="suggestions">
      {IDEAS.map((s) => <GlowCard key={s.title} className="suggestion" onClick={() => { onMode({ ...mode, goal: !!s.goal }); onPick(s.text); }}>
        <span className="ico">{s.icon}</span>
        <div className="title">{s.title}</div>
        <div className="desc">{s.desc}</div>
      </GlowCard>)}
    </div>
    {children}
  </div>;
}

/** The Agent section in Settings. */
/** The switch for the user's own apps, in agent mode and coding mode. */
export function AppsSection({ settings: s, save }: { settings: Settings; save: (patch: Partial<Settings>) => void }) {
  const [warn, setWarn] = useState(false);
  return <div className="section">
    <span className="label">Your apps</span>
    <div className="card">
      <div className="setting">
        <div><div className="t">Let the AI use your apps</div><div className="d">In agent mode and coding mode, the AI can open the apps on this computer, read what they show, click and type in them, and close them. It asks you once for each app in each chat. It never gets terminals, code editors, password managers, File Explorer, Windows' settings or OpenClose itself. Works on Windows for now.</div></div>
        <Toggle on={!!s.appControl} onChange={(v) => (v ? setWarn(true) : save({ appControl: false }))} label="Let the AI use your apps" />
      </div>
    </div>
    {warn && <Confirm title="Let the AI use your apps?" danger={false} confirmLabel="Turn it on"
      body="In an app you allow, the AI can do what you can do there, and it can make mistakes. Something an app shows, such as a message or a web page, could also try to trick it. Some things can't be undone, so keep an eye on it, and press Stop if it does something you don't want. Allow only the apps it needs, and think twice before allowing a web browser, where you are signed in to your accounts."
      onCancel={() => setWarn(false)} onConfirm={() => { save({ appControl: true }); setWarn(false); }} />}
  </div>;
}

export function AgentSection({ settings: s, save, onError }: { settings: Settings; save: (patch: Partial<Settings>) => void; onError: (m: string) => void }) {
  const gmail = useGmail();
  const [connect, setConnect] = useState(false);
  const [trust, setTrust] = useState(false);
  return <div className="section">
    <span className="label">Agent</span>
    <div className="card">
      <div className="setting">
        <div><div className="t">Gmail</div><div className="d">{gmail ? <>Emails are sent from {gmail}. OpenClose never reads your mail.</> : "Connect your Gmail so the agent can send emails and files for you. OpenClose never reads your mail."}</div></div>
        <button className="btn small" disabled={gmail === undefined} onClick={() => setConnect(true)}><IMail size={14} /> {gmail ? "Change…" : "Connect…"}</button>
      </div>
      <div className="setting">
        <div><div className="t">Email contacts without asking</div><div className="d">Normally you see every email and press Send yourself. With this on, the agent emails people in your contacts by itself, files included. Anyone else still needs your OK.</div></div>
        <Toggle on={!!s.mailContacts} onChange={(v) => (v ? setTrust(true) : save({ mailContacts: false }))} label="Email contacts without asking" />
      </div>
      <div className="setting">
        <div><div className="t">Let the agent search the web</div><div className="d">It can look things up and find pictures. It writes the search words itself, and search engines see them. OpenClose downloads the best pages for it to read.</div></div>
        <Toggle on={!s.noAgentSearch} onChange={(v) => save({ noAgentSearch: !v })} label="Let the agent search the web" />
      </div>
    </div>
    {connect && <GmailDialog gmail={gmail ?? ""} close={() => setConnect(false)} onError={onError} />}
    {trust && <Confirm title="Email contacts without asking?" danger={false} confirmLabel="Turn it on"
      body="An email can't be taken back. The agent can pick the wrong file or misunderstand you, and a web page or document it reads could try to trick it into sending something. Turn this on only if you are fine with it emailing any file on this computer to people in your contacts without showing you first."
      onCancel={() => setTrust(false)} onConfirm={() => { save({ mailContacts: true }); setTrust(false); }} />}
  </div>;
}
