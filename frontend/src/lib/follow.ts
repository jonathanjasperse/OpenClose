import { useRef, type WheelEvent } from "react";

/** How close to the end still counts as "at the end", in pixels. */
const NEAR_END = 32;

/**
 * Keeps a scrolling box showing its newest content (the bottom) while that
 * content grows, the way a chat follows a reply as it's written.
 *
 * It lets go the moment the person scrolls up (mouse wheel, touchpad, keys,
 * scroll bar or touch) and then stays out of their way until they scroll back
 * down to the end. Deciding by distance alone ("within 120px of the bottom")
 * doesn't work: a single wheel step up is about 100px, so it still counted as
 * following and the next re-render pulled the view straight back down.
 */
export function useFollow<T extends HTMLElement>() {
  const ref = useRef<T>(null);
  const following = useRef(true);
  const lastTop = useRef(0);

  const gap = (el: HTMLElement) => el.scrollHeight - el.scrollTop - el.clientHeight;
  // New content only ever pushes the end further down, so if the view moved
  // up and isn't sitting at the end, the person scrolled it.
  const movedUp = (el: HTMLElement) => el.scrollTop < lastTop.current - 1 && gap(el) > 2;

  /**
   * Call after the content changed: scrolls to the end while following.
   * `force` starts following again (a new chat, or a message just sent).
   * Whether the person scrolled away is decided only from their own input
   * and scroll events: during a re-render the browser can briefly pull the
   * view up by itself, which mustn't count as them scrolling.
   */
  const keepUp = (force = false) => {
    const el = ref.current;
    if (!el) return;
    if (force) following.current = true;
    if (!following.current) return;
    el.scrollTop = el.scrollHeight;
    lastTop.current = el.scrollTop;
  };

  const handlers = {
    onScroll: () => {
      const el = ref.current;
      if (!el) return;
      if (movedUp(el)) following.current = false;
      else if (gap(el) <= NEAR_END) following.current = true;
      lastTop.current = el.scrollTop;
    },
    onWheel: (e: WheelEvent) => {
      const el = ref.current;
      if (!el || e.ctrlKey) return;
      // A wheel or touchpad turn upwards lets go before the view has even
      // moved, so a re-render in between can't pull it back down.
      if (e.deltaY < 0 && scrollsBox(e.target, el)) following.current = false;
      // Scrolling down onto the end picks it up again, even when the reply
      // grows a little more before the view gets there.
      else if (e.deltaY > 0 && gap(el) - e.deltaY <= NEAR_END) following.current = true;
    },
  };

  return { ref, keepUp, handlers };
}

/**
 * Whether scrolling up over `target` moves `box` itself: the box isn't at the
 * top already, and no scrollable panel inside it (an opened thought card, say)
 * takes the scroll first.
 */
function scrollsBox(target: EventTarget, box: HTMLElement | null) {
  if (!box || box.scrollTop <= 0) return false;
  for (let n = target as HTMLElement | null; n && n !== box; n = n.parentElement) {
    if (n.scrollTop > 0 && n.scrollHeight > n.clientHeight && /auto|scroll/.test(getComputedStyle(n).overflowY)) {
      return false;
    }
  }
  return true;
}
