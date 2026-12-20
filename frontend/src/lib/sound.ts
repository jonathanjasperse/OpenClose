import askUrl from "../assets/ask.mp3";
import doneUrl from "../assets/notification.mp3";

let done: HTMLAudioElement | null = null;
let ask: HTMLAudioElement | null = null;

/** Plays the short chime that says a reply has finished. */
export function playDone() {
  done ??= new Audio(doneUrl);
  done.currentTime = 0;
  // A sound that can't play (no speakers, the window not allowed to yet) is
  // no reason to bother anyone.
  done.play().catch(() => {});
}

/** Plays the alert that says the AI is waiting for permission. */
export function playAsk() {
  ask ??= new Audio(askUrl);
  ask.currentTime = 0;
  ask.play().catch(() => {});
}
