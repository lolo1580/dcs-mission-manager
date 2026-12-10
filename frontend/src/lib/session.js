/**
 * Session store for the multi-user server profile.
 *
 * The desktop has no accounts and never asks for a login; in server mode the
 * application waits for `/api/health` (or the session endpoint) before showing
 * the shell. This store keeps the current user and exposes the two operations
 * the UI needs: login and logout.
 */
import { writable, derived, get } from 'svelte/store';

export const appMode = writable('desktop');
export const sessionUser = writable(null);
export const sessionLoading = writable(true);
export const sessionError = writable('');

export const isServer = derived(appMode, ($mode) => $mode === 'server');
export const isAdmin = derived(sessionUser, ($user) => $user?.role === 'admin');

export async function loadSession() {
  sessionLoading.set(true);
  sessionError.set('');
  try {
    const healthResponse = await fetch('/api/health', { headers: { Accept: 'application/json' } });
    // A 503 still carries the profile in its body (a server whose database is
    // down). Parse it before deciding which shell to render, otherwise the
    // desktop navigation is shown without a login.
    const health = await healthResponse.json().catch(() => ({}));
    if (health?.mode) appMode.set(health.mode);
    if (!healthResponse.ok) {
      sessionError.set(health?.error ?? `${healthResponse.status}`);
    }
    if (health?.mode !== 'server') {
      sessionUser.set(null);
      return;
    }
    const response = await fetch('/api/auth/session', { headers: { Accept: 'application/json' } });
    if (!response.ok) throw new Error(`${response.status}`);
    const body = await response.json();
    sessionUser.set(body.user ?? null);
  } catch (error) {
    sessionError.set(error.message);
  } finally {
    sessionLoading.set(false);
  }
}

export async function login(username, password) {
  const response = await fetch('/api/auth/login', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ username, password }),
  });
  if (!response.ok) {
    let detail = `${response.status}`;
    try {
      const body = await response.json();
      if (body?.error) detail = body.error;
    } catch {
      /* keep the status */
    }
    throw new Error(detail);
  }
  const body = await response.json();
  sessionError.set('');
  sessionUser.set(body.user);
  return body.user;
}

export async function logout() {
  try {
    await fetch('/api/auth/logout', { method: 'POST' });
  } finally {
    sessionUser.set(null);
  }
}

export async function refreshSession() {
  if (get(appMode) !== 'server') return;
  try {
    const response = await fetch('/api/auth/session');
    if (response.status === 401) {
      sessionUser.set(null);
      sessionError.set('session-expired');
      return;
    }
    if (!response.ok) return;
    const body = await response.json();
    sessionUser.set(body.user ?? null);
  } catch {
    /* transient server error: keep the current session */
  }
}
