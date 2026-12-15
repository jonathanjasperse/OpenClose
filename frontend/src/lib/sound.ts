import doneUrl from "../assets/notification.mp3";

let done: HTMLAudioElement | null = null;

/** Plays the short chime that says a reply has finished. */
export function playDone() {
  done ??= new Audio(doneUrl);
  done.currentTime = 0;
  // A sound that can't play (no speakers, the window not allowed to yet) is
  // no reason to bother anyone.
  done.play().catch(() => {});
}
