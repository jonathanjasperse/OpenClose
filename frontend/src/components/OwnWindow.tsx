// A window of its own for a chat, a terminal, the browser or the AI's
// terminal (see popout.go). Closing it gives what it shows back to the main
// window.
import { useCallback, useEffect, useRef, useState } from "react";
import App from "../App";
import { errText, on, ownWindow } from "../lib/api";
import type { ChatState, Settings, TerminalState, ToWindow, WindowInfo } from "../lib/types";
import { setTheme } from "../lib/theme";
import { BrowserPane } from "./BrowserPane";
import { CommandsPane } from "./CommandsPane";
import { IEye, IGlobe, ITerminal } from "./Icons";
import { Toasts, type Toast } from "./Popover";
import { TerminalPane, type TerminalHandle } from "./TerminalPane";
import { OwnTitleBar } from "./TitleBar";

export function OwnWindow() {
  const [info, setInfo] = useState<WindowInfo | null>(null);
  useEffect(() => { ownWindow.info().then(setInfo).catch(() => {}); }, []);
  if (!info) return <div className="app"><div className="titlebar" /><div /></div>;
  return info.kind === "chat" ? <App own={JSON.parse(info.state) as ChatState} /> : <ToolWindow info={info} />;
}

function ToolWindow({ info }: { info: WindowInfo }) {
  const [state] = useState(() => JSON.parse(info.state) as TerminalState & { url?: string });
  const [now, setNow] = useState<ToWindow>({});
  const [show, setShow] = useState(() => (state.url ? { url: state.url, n: 1 } : null));
  const [toasts, setToasts] = useState<Toast[]>([]);
  const url = useRef(state.url ?? "");
  const pane = useRef<TerminalHandle>(null);
  const onError = useCallback((text: string) => {
    const id = Date.now() + Math.random();
    setToasts((t) => [...t, { id, text, kind: "error" }]);
    setTimeout(() => setToasts((t) => t.filter((x) => x.id !== id)), 15000);
  }, []);
  const leave = useCallback(async () => {
    if (info.kind !== "terminal") { ownWindow.leave({ url: url.current }); return; }
    const saved = await pane.current?.leave().catch(() => null);
    ownWindow.leave(saved ? { ...state, ...saved } : state);
  }, [info.kind, state]);
  useEffect(() => {
    const offs = [
      on<string>("told", (text) => {
        const message = JSON.parse(text) as ToWindow;
        if (message.page) setShow({ url: message.page, n: Date.now() });
        else setNow(message);
      }),
      on<Settings>("settings", (s) => setTheme(s.theme)),
      on("close-requested", leave),
    ];
    ownWindow.ready().catch((e) => onError(errText(e)));
    return () => offs.forEach((off) => off());
  }, [leave, onError]);
  const onPage = useCallback((page: string) => { if (page) url.current = page; }, []);

  const chat = now.chatId ?? null, working = !!now.working;
  const printed = now.printed ?? none;
  return (
    <div className="app">
      <OwnTitleBar mac={info.platform === "darwin"} title={info.title} onBack={leave}
        icon={info.kind === "terminal" ? <ITerminal size={15} /> : info.kind === "browser" ? <IGlobe size={15} /> : <IEye size={15} />} />
      <main className="main">
        {info.kind === "terminal" ? <TerminalPane ref={pane} active project={state.project} saved={state} onRan={() => {}}
            onAddress={(to) => ownWindow.tellMain({ printed: to })} onShow={(to) => ownWindow.tellMain({ page: to })} onError={onError} />
          : info.kind === "browser" ? <BrowserPane active chatId={chat} working={working} printed={printed} show={show} onPage={onPage} />
          : <CommandsPane active chatId={chat} working={working} />}
      </main>
      <Toasts items={toasts} onDismiss={(id) => setToasts((t) => t.filter((x) => x.id !== id))} />
    </div>
  );
}
const none: string[] = [];
