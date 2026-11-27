/**
 * Command palette state and fuzzy scoring. The scoring function is pure so it
 * can be tested with Node's built-in test runner.
 */
import { writable } from 'svelte/store';

export const paletteOpen = writable(false);

export function openPalette() {
  paletteOpen.set(true);
}

export function closePalette() {
  paletteOpen.set(false);
}

/**
 * Score a result against a query. 0 means "no match". A contiguous substring
 * wins; otherwise the characters must appear in order, with a bonus for word
 * starts and consecutive characters.
 */
export function scoreMatch(query, text) {
  const q = String(query ?? '').trim().toLowerCase();
  if (!q) return 1;
  const haystack = String(text ?? '').toLowerCase();
  const direct = haystack.indexOf(q);
  if (direct >= 0) return 1000 - direct;

  let position = 0;
  let score = 0;
  let streak = 0;
  for (const char of q) {
    const found = haystack.indexOf(char, position);
    if (found < 0) return 0;
    const previous = found > 0 ? haystack[found - 1] : ' ';
    score += 2;
    if (previous === ' ' || previous === '-' || previous === '_' || previous === '/' || previous === '.') {
      score += 8;
    }
    if (found === position) {
      streak += 1;
      score += streak;
    } else {
      streak = 0;
    }
    position = found + 1;
  }
  return score;
}
