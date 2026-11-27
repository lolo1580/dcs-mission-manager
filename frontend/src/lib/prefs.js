/**
 * Small persisted-store helper for table filters.
 *
 * Each component keeps a versioned key in localStorage, so a schema change can
 * bump the prefix instead of interpreting an old shape. Storage failures (full,
 * disabled, private mode) are ignored: the filter still works for the session.
 */
import { writable } from 'svelte/store';

const PREFIX = 'dcsmanager.pref.v1.';

export function persisted(key, initial) {
  let value = initial;
  if (typeof window !== 'undefined') {
    try {
      const raw = window.localStorage.getItem(PREFIX + key);
      if (raw !== null) {
        const parsed = JSON.parse(raw);
        if (parsed !== null && typeof parsed === typeof initial) value = parsed;
      }
    } catch {
      /* keep the default */
    }
  }

  const store = writable(value);
  if (typeof window !== 'undefined') {
    store.subscribe((next) => {
      try {
        window.localStorage.setItem(PREFIX + key, JSON.stringify(next));
      } catch {
        /* storage full or disabled */
      }
    });
  }
  return store;
}

export function resetPersisted(key) {
  if (typeof window === 'undefined') return;
  try {
    window.localStorage.removeItem(PREFIX + key);
  } catch {
    /* ignore */
  }
}
