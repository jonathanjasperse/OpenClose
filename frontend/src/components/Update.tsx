import { useState } from "react";
import type { DownloadProgress, Settings, UpdateInfo } from "../lib/types";
import { api, errText } from "../lib/api";
import { size } from "../lib/format";
import { Toggle } from "./Glow";
import { IDownload } from "./Icons";
import { Confirm } from "./Popover";
import { DownloadBar } from "./Welcome";

type Props = { update: UpdateInfo; progress?: DownloadProgress; platform: string; onError: (m: string) => void };

/** The button that takes an update to its next step: download, then install. */
function Next({ update: u, progress, platform, onError }: Props) {
  const [sure, setSure] = useState(false);
  const run = (act: Promise<unknown>) => { act.catch((e) => onError(errText(e))); };
  if (u.state === "downloading") return <div className="update-progress">
    <DownloadBar p={progress?.state === "downloading" ? progress : undefined} />
    <button className="btn small" onClick={() => api.cancelDownload("update")}>Cancel</button>
  </div>;
  return <>
    {u.state === "ready"
      ? <button className="btn small primary" onClick={() => setSure(true)}>Install</button>
      : <button className="btn small primary" title={`Downloads ${size(u.size)} from GitHub`} onClick={() => run(api.downloadUpdate())}><IDownload size={14} /> Update</button>}
    {sure && <Confirm title={`Install OpenClose ${u.version}?`} confirmLabel="Close and install" danger={false}
      body={<>OpenClose closes and the installer opens. {platform === "darwin" ? "Drag OpenClose into Applications there and replace the old one." : "Follow its steps, and it opens OpenClose again."} Your
        chats, files and models stay. Replies still being written and programs in your terminals stop, so let them finish first, and save what is open in the code editor.</>}
      onCancel={() => setSure(false)} onConfirm={() => { setSure(false); run(api.installUpdate()); }} />}
  </>;
}

const title = (u: UpdateInfo) => (u.state === "downloading" ? `Downloading OpenClose ${u.version}` : `OpenClose ${u.version} ${u.state === "ready" ? "is ready to install" : "is out"}`);

/** Says in the sidebar that a newer version is out. */
export function UpdateNotice({ onLater, ...p }: Props & { onLater: () => void }) {
  const { update: u } = p;
  return <div className="update-notice" role="status">
    <div><b>{title(u)}</b>
      <button className="link" onClick={() => api.openURL(u.page)}>What's new</button></div>
    <div className="update-buttons">
      <Next {...p} />
      {u.state !== "downloading" && <button className="btn small ghost" title="Hides this for three days. You can still update in Settings."
        onClick={onLater}>Later</button>}
    </div>
  </div>;
}

/** The switch for the daily check in Settings, and what it found. */
export function UpdateSetting({ settings: s, save, ...p }: Props & { settings: Settings; save: (patch: Partial<Settings>) => void }) {
  const [said, setSaid] = useState("");
  const check = async () => {
    setSaid("Asking GitHub…");
    try { setSaid((await api.checkForUpdate()).version ? "" : "There is no newer version to install."); }
    catch (e) { setSaid(errText(e)); }
  };
  const u = p.update;
  return <>
    <div className="setting">
      <div><div className="t">Check for updates</div><div className="d">Once a day, OpenClose asks its page on GitHub whether a newer version is out. Nothing about you is sent. An update is only downloaded and installed when you press the button for it. The phone app has its own switch.</div></div>
      <Toggle on={!s.noUpdateCheck} onChange={(v) => save({ noUpdateCheck: !v })} label="Check for updates" />
    </div>
    <div className="setting">
      {u.version ? <>
        <div><div className="t">{title(u)}</div>
          <div className="d">{size(u.size)}. <button className="link" onClick={() => api.openURL(u.page)}>What's new</button></div></div>
        <Next {...p} />
      </> : <>
        <div className="d" role="status">{said || "You can also look for a newer version yourself."}</div>
        <button className="btn small" disabled={said.endsWith("…")} onClick={check}>Check now</button>
      </>}
    </div>
  </>;
}
