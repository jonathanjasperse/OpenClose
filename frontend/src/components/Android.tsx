import { useCallback, useEffect, useState } from "react";
import type { DownloadProgress, Settings } from "../lib/types";
import { api, errText, on } from "../lib/api";
import { gb } from "../lib/format";
import { Dialog } from "./Dialog";
import { Toggle } from "./Glow";
import { ICheck, IDownload, IWarn } from "./Icons";
import { Confirm } from "./Popover";
import { DownloadBar } from "./Welcome";

type Status = Awaited<ReturnType<typeof api.androidStatus>>;

/** Google's license, which the user reads and accepts before the tools are
 *  downloaded. What is accepted is exactly the text shown here. */
function LicenseDialog({ close, accept }: { close: () => void; accept: (text: string) => void }) {
  const [text, setText] = useState("");
  const [error, setError] = useState("");
  const load = useCallback(() => {
    setError("");
    api.androidLicense().then(setText).catch((e) => setError(errText(e)));
  }, []);
  useEffect(load, [load]);
  return <Dialog title="Google's license" close={close}>
    <p>The Android tools are made by Google. Read its license below. If you accept it, the download starts.</p>
    {error
      ? <div className="note" role="alert"><IWarn size={14} /> <span>{error} <button className="link" onClick={load}>Try again</button></span></div>
      : <div className="license-text" tabIndex={0} aria-label="License text">{text || "Getting it from Google…"}</div>}
    <div className="modal-actions">
      <button className="btn ghost" onClick={close}>Cancel</button>
      <button className="btn primary" disabled={!text} onClick={() => accept(text)}>Accept and install</button>
    </div>
  </Dialog>;
}

/** The switch for Android app testing, and under it the tools it needs. */
export function AndroidSetting({ settings: s, save, progress, onError }: {
  settings: Settings; save: (patch: Partial<Settings>) => void; progress?: DownloadProgress; onError: (m: string) => void;
}) {
  const [status, setStatus] = useState<Status>();
  const [license, setLicense] = useState(false);
  const [remove, setRemove] = useState(false);
  const load = useCallback(() => api.androidStatus().then(setStatus).catch(() => {}), []);
  useEffect(() => {
    load();
    return on<Status>("android", setStatus);
  }, [load]);

  const install = async (text: string) => {
    setLicense(false);
    try { await api.installAndroid(text); } catch (e) { onError(errText(e)); }
    load();
  };
  const downloading = status?.installing && progress?.state !== "done";
  return <div className="setting" style={{ display: "block" }}>
    <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 20 }}>
      <div><div className="t">Android app testing</div><div className="d">For people making Android apps. The AI can build your app and try it on an emulated phone, out of sight: open it, tap, type and read its crashes. The phone starts empty each time, and it doesn't use a real phone you plug in. Apps in it can use the internet and reach servers on this computer. Works on Windows for now. Leave it off otherwise, so the AI isn't given tools it won't use.</div></div>
      <Toggle on={!!s.androidTesting} onChange={(v) => save({ androidTesting: v })} label="Android app testing" />
    </div>
    {status?.supported && (s.androidTesting || status.installing || status.own > 0) && <div className="android-tools">
      {status.installing ? <>
        {downloading ? <DownloadBar p={progress?.state === "downloading" ? progress : undefined} />
          : <div className="d" role="status">Unpacking the tools. This takes a minute or two…</div>}
        {downloading && <button className="btn small" onClick={() => api.cancelDownload("android-tools")}>Cancel</button>}
      </> : <>
        <div className="d">
          {status.ready
            ? <><ICheck size={14} /> The Android tools are ready.{status.studio && " Some of them are Android Studio's."}</>
            : status.download > 0
              ? <>This needs Java, Gradle and Google's Android tools: a download of {gb(status.download)}, about {gb(status.disk)} on your disk.{status.studio && " The rest comes from Android Studio on this computer."} They come from Google, Gradle and Adoptium.</>
              : <>The tools from Android Studio on this computer will do. You only need to accept Google's license.</>}
        </div>
        <div className="android-buttons">
          {!status.ready && <button className="btn small primary" onClick={() => (status.accepted ? install("") : setLicense(true))}>
            <IDownload size={14} /> {status.download > 0 ? "Install Android tools" : "Read the license"}
          </button>}
          {status.own > 0 && <button className="btn small" onClick={() => setRemove(true)}>Remove</button>}
        </div>
      </>}
    </div>}
    {license && <LicenseDialog close={() => setLicense(false)} accept={install} />}
    {remove && <Confirm title="Remove the Android tools?" confirmLabel="Remove"
      body={<>This frees about {gb(status?.own ?? 0)}. Your projects and Android Studio stay as they are. You can install the tools again later.</>}
      onCancel={() => setRemove(false)}
      onConfirm={() => { setRemove(false); api.removeAndroid().catch((e) => onError(errText(e))).finally(load); }} />}
  </div>;
}
