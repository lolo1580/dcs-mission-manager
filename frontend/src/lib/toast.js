import { get, writable } from 'svelte/store';

export const toasts = writable([]);
let nextID = 1;
/** id -> { handle, remaining, startedAt } */
const timers = new Map();

/**
 * Show a short confirmation or error in the corner of the window.
 *
 * The third argument is either a duration in milliseconds (the historical
 * signature) or an options object with `duration`, `actionLabel` and `onAction`.
 * An action turns the toast into a one-click undo.
 */
export function showToast(message, tone = 'info', options = 3600) {
  const opts = typeof options === 'number' ? { duration: options } : options ?? {};
  const id = nextID++;
  const toast = {
    id,
    message,
    tone,
    actionLabel: opts.actionLabel ?? '',
    onAction: typeof opts.onAction === 'function' ? opts.onAction : null,
  };
  toasts.update((list) => [...list, toast]);
  arm(id, opts.duration ?? 3600);
  return id;
}

function arm(id, duration) {
  if (!(duration > 0) || typeof window === 'undefined') return;
  const entry = { remaining: duration, startedAt: Date.now(), handle: null };
  entry.handle = window.setTimeout(() => dismissToast(id), duration);
  timers.set(id, entry);
}

/** Pause the dismiss timer while the pointer or keyboard is on the toast. */
export function pauseToast(id) {
  const entry = timers.get(id);
  if (!entry || entry.handle === null) return;
  window.clearTimeout(entry.handle);
  entry.remaining = Math.max(0, entry.remaining - (Date.now() - entry.startedAt));
  entry.handle = null;
  timers.set(id, entry);
}

/** Resume a paused toast, dismissing it at once if its time already elapsed. */
export function resumeToast(id) {
  const entry = timers.get(id);
  if (!entry || entry.handle !== null) return;
  if (entry.remaining <= 0) {
    dismissToast(id);
    return;
  }
  entry.startedAt = Date.now();
  entry.handle = window.setTimeout(() => dismissToast(id), entry.remaining);
  timers.set(id, entry);
}

export function dismissToast(id) {
  const entry = timers.get(id);
  if (entry?.handle) window.clearTimeout(entry.handle);
  timers.delete(id);
  toasts.update((list) => list.filter((toast) => toast.id !== id));
}

/** Run the toast's action (an undo), then dismiss it. */
export async function runToastAction(id) {
  const toast = get(toasts).find((item) => item.id === id);
  dismissToast(id);
  if (!toast?.onAction) return;
  try {
    await toast.onAction();
  } catch (error) {
    showToast(String(error?.message ?? error), 'error');
  }
}
