// The AI's terminal in the side panel: the commands it runs, what they print
// as they print it, and how they ended. It is only for watching. The AI works
// in a copy of the project, and never in the terminals beside this one.
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { AICommand } from "../lib/types";
import { api } from "../lib/api";
import { useFollow } from "../lib/follow";
import { ended } from "../lib/commands";
import { IEye } from "./Icons";

export function CommandsPane({ active, chatId, working }: {
  active: boolean; chatId: string | null;
  /** The AI is writing a reply in this chat. */
  working: boolean;
}) {
  const list = useCommands(chatId, active, working);
  const { ref, keepUp, handlers } = useFollow<HTMLDivElement>();
  useLayoutEffect(() => keepUp(true), [chatId, active]); // eslint-disable-line react-hooks/exhaustive-deps
  useLayoutEffect(() => keepUp());
  return (
    <div className="pane" hidden={!active}>
      <div className="pane-caption"><IEye size={14} /> <span>What the AI runs, live. It works in a copy of your project, and you can only watch here.</span></div>
      <div className="ai-term" ref={ref} {...handlers} tabIndex={0} role="log" aria-label="Commands the AI ran">
        {list.length === 0 && <p>Nothing yet. When the AI runs a command in this chat, it shows here.</p>}
        {list.map((c) => <div key={c.id} className="ai-command">
          <div className="ran"><span>{c.where}&gt;</span> {c.text}</div>
          {c.output && <div className="printed">{c.output}</div>}
          {c.state === "running" ? <span className="cursor" aria-label="Running" /> : <div className="ended">{ended(c)}</div>}
        </div>)}
      </div>
    </div>
  );
}

/** A chat's commands, kept up to date while someone looks. */
function useCommands(chatId: string | null, looking: boolean, working: boolean): AICommand[] {
  const [shown, setShown] = useState<{ chat: string | null; list: AICommand[] }>({ chat: null, list: [] });
  const have = useRef<{ chat: string | null; n: number; list: AICommand[] }>({ chat: null, n: 0, list: [] });
  useEffect(() => {
    if (!looking || !chatId) return;
    let on = true, timer = 0;
    const look = async () => {
      if (have.current.chat !== chatId) have.current = { chat: chatId, n: 0, list: [] };
      const had = have.current;
      const news = await api.watchCommands(chatId, had.n).catch(() => null);
      if (!on) return;
      if (news?.list?.length) {
        const byId = new Map(had.list.map((c) => [c.id, c]));
        for (const c of news.list) byId.set(c.id, c);
        // The app keeps the newest ones too.
        const list = [...byId.values()].sort((a, b) => a.id - b.id).slice(-40);
        have.current = { chat: chatId, n: news.n, list };
      }
      setShown((s) => (s.chat === chatId && s.list === have.current.list ? s : { chat: chatId, list: have.current.list }));
      // A web app can go on after the reply, so look now and then.
      if (working || have.current.list.some((c) => c.state === "running")) timer = window.setTimeout(look, working ? 250 : 1000);
    };
    look();
    return () => { on = false; clearTimeout(timer); };
  }, [chatId, looking, working]);
  return shown.chat === chatId ? shown.list : [];
}
