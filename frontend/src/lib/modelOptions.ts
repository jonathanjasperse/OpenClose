// Helpers for the advanced model settings dialog.

/** Cache precisions offered for keys and values; 0 is Auto. */
export const CACHE_BITS = [0, 4, 8, 16, 32];

export const bitsName = (bits: number) => (bits ? `${bits} bit` : "Auto");

/** The shortest context length offered. */
export const MIN_CONTEXT = 4096;

/** How many positions the context slider has from end to end. */
export const SLIDER_STEPS = 1000;

/**
 * The context slider is spaced by doublings, so 4K to 8K takes as much of the
 * track as 512K to 1M and short lengths stay easy to pick. Lengths round to
 * the nearest 1,024 and catch on exact doublings (8K, 16K, 32K...) when close.
 */
export function lengthAt(position: number, max: number): number {
  if (max <= MIN_CONTEXT) return max;
  if (position >= SLIDER_STEPS) return max;
  const doublings = Math.log2(max / MIN_CONTEXT) * (position / SLIDER_STEPS);
  const nearest = Math.round(doublings);
  if (Math.abs(doublings - nearest) < 0.02) return Math.min(MIN_CONTEXT * 2 ** nearest, max);
  const n = Math.round((MIN_CONTEXT * 2 ** doublings) / 1024) * 1024;
  return Math.min(Math.max(n, MIN_CONTEXT), max);
}

/** Where a length sits on the slider. */
export function positionOf(length: number, max: number): number {
  if (max <= MIN_CONTEXT) return SLIDER_STEPS;
  const n = Math.min(Math.max(length, MIN_CONTEXT), max);
  return Math.round((Math.log2(n / MIN_CONTEXT) / Math.log2(max / MIN_CONTEXT)) * SLIDER_STEPS);
}

/** Short form for the ends of the slider: 4K, 128K, 1M. */
export function shortLength(n: number): string {
  if (n >= 1048576 && n % 1048576 === 0) return `${n / 1048576}M`;
  return `${Math.round(n / 1024)}K`;
}

export const fullLength = (n: number) => n.toLocaleString("en-US");
