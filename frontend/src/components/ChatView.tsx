import { Activity } from "./Coding";
import { useEffect, useLayoutEffect, useState } from "react";
import type { Chat, Live } from "../lib/types";
import { useFollow } from "../lib/follow";
import { useChatZoom } from "../lib/zoom";
import { when } from "../lib/format";
import { AssistantMessage, ReplyBody, SourcesRow, UserMessage } from "./Message";
import { Shine, ThinkingLine, ThoughtCard } from "./Thinking";
import { ITerminal } from "./Icons";
import { FindBar } from "./Find";

/** The conversation thread, including the reply that is being written. */
export function ChatView({
  chat, live, showThinking, focused = true, onRedo, onImage, onMarkup, onError, onWatch,
}: {
  /** With several chats on screen, the one the keyboard is for. */
  focused?: boolean;
  chat: Chat; live?: Live; showThinking: boolean;
  /** Show the command the AI is running in the side panel. */
  onWatch?: () => void;
  onRedo: () => void; onImage: (src: string) => void; onError: (m: string) => void;
  onMarkup: (src: string, caption?: string) => void;
}) {
  // Follow the reply as it streams. Scrolling up to read lets go straight
  // away; scrolling back down to the end picks it up again.
  const { ref: scroller, keepUp, handlers } = useFollow<HTMLDivElement>();
  // Opening a chat, or a new reply starting (a message was just sent): go to the end.
  useLayoutEffect(() => keepUp(true), [chat.id]);
  useLayoutEffect(() => { if (live) keepUp(true); }, [live?.assistantId]);
  useLayoutEffect(() => keepUp());
  const zoom = useChatZoom(scroller, focused);

  // Ctrl+F (Cmd+F on a Mac) finds text in this chat. The count goes up with
  // each press so the open box takes the cursor again.
  const [find, setFind] = useState(0);
  useEffect(() => {
    if (!focused) { setFind(0); return; }
    const mac = /Mac|iPhone|iPad/.test(navigator.platform);
    const key = (e: KeyboardEvent) => {
      if (e.key.toLowerCase() !== "f" || e.altKey || e.shiftKey || !(mac ? e.metaKey : e.ctrlKey)) return;
      if (document.querySelector(".modal-backdrop")) return; // a dialog is open
      e.preventDefault();
      setFind((n) => n + 1);
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, [focused]);

  const msgs = chat.messages;
  const lastCompacted = msgs.reduce((acc, m, i) => (m.compacted ? i : acc), -1);
  const lastAssistant = (() => {
    for (let i = msgs.length - 1; i >= 0; i--) if (msgs[i].role === "assistant") return i;
    return -1;
  })();

  return (<>
    {find > 0 && <FindBar open={find} scope={chat.id} box={scroller} onClose={() => setFind(0)} />}
    <div className="chat-scroll" ref={scroller} {...handlers}>
      <div className="thread" style={{ zoom }}>
        {msgs.map((m, i) => (
          <div key={m.id}>
            {m.auto ? (
              <div className="compact-note">Went on with the goal by itself · {when(m.created)}</div>
            ) : m.role === "user" ? (
              <>
                <Activity actions={m.actions} reply={m.id} onImage={onImage} onMarkup={onMarkup} />
                <UserMessage m={m} onImage={onImage} />
              </>
            ) : (
              <AssistantMessage m={m} coding={chat.coding} agent={chat.agent} showThinking={showThinking} canRedo={!chat.coding && !chat.agent && !live && i === lastAssistant && i === msgs.length - 1}
                onRedo={onRedo} onError={onError} onImage={onImage} onMarkup={chat.coding ? onMarkup : undefined} />
            )}
            {i === lastCompacted && (
              <div className="compact-note">Earlier messages were summarized so the conversation can keep going</div>
            )}
          </div>
        ))}
        {live && <LiveReply key={live.assistantId} live={live} coding={chat.coding} agent={chat.agent} showThinking={showThinking} onImage={onImage} onMarkup={onMarkup} onWatch={onWatch} />}
      </div>
    </div>
  </>);
}

function LiveReply({ live, coding, agent, showThinking, onImage, onMarkup, onWatch }: {
  live: Live; coding?: boolean; agent?: boolean; showThinking: boolean; onImage: (src: string) => void; onMarkup: (src: string, caption?: string) => void;
  onWatch?: () => void;
}) {
  const thinkingNow = !!live.thinking && !live.content;
  const waiting = !live.content && !live.thinking;
  return (
    <div className="msg assistant">
      {/* A chat only shows the pictures the AI found; the action list is for projects. */}
      {(coding || agent) && <Activity agent={agent} actions={live.actions} approval={live.approval} onImage={onImage} onMarkup={onMarkup} shots={false} />}
      {live.compacted && <div className="compact-note">{live.compacted}</div>}
      {!coding && live.thinking && (showThinking ? (
        <ThoughtCard text={live.thinking} active={thinkingNow} defaultOpen={false} since={live.started}
          secondsTaken={live.thinkStart && live.thinkEnd ? (live.thinkEnd - live.thinkStart) / 1000 : undefined} />
      ) : thinkingNow ? <ThinkingLine text="Thinking" since={live.started} /> : null)}
      <ReplyBody text={live.content} actions={live.actions} sources={live.sources} stream coding={coding}
        onImage={onImage} onMarkup={coding ? onMarkup : undefined} />
      {live.sources.length > 0 && <SourcesRow sources={live.sources} />}
      {/* The working line stays below what has been written so far, so a long
          reply still shows at its end that the AI is busy. */}
      {coding ? (
        showThinking && live.thinking
          ? <ThoughtCard coding active status={live.status} text={live.thinking} since={live.started} />
          : <ThinkingLine text={live.status || "Working"} since={live.started} />
      ) : live.status ? (
        // While a thought card or the Thinking line is already showing above,
        // a search only adds its status beneath instead of replacing it.
        live.thinking
          ? <div className="status-line fade-in"><Shine>{live.status}</Shine></div>
          : <ThinkingLine text={live.status} since={live.started} />
      ) : waiting ? (
        <ThinkingLine text="Thinking" since={live.started} />
      ) : null}
      {onWatch && live.command && !live.approval && (
        <button key={live.command} className="watch" onClick={onWatch} title="Watch this command in the AI terminal">
          <ITerminal size={14} /><code>{live.command}</code><span>Watch</span>
        </button>
      )}
    </div>
  );
}
