/**
 * Training-range store.
 *
 * The backend already computes CEP, bias and the deterministic debrief; this
 * module only fetches and keeps the filters. Filters are persisted like every
 * other table in the application.
 */
import { get, writable } from 'svelte/store';
import { persisted } from './prefs.js';

export const rangeAircraft = persisted('range.aircraft', '');
export const rangeWeapon = persisted('range.weapon', '');
export const rangePilot = persisted('range.pilot', '');
export const rangeDays = persisted('range.days', 30);
export const rangeAutoRefresh = persisted('range.auto', true);

// Incremented by the SSE stream for every ingested pass. The panel uses it to
// refresh once after a salvo instead of firing one request per rocket.
export const rangeRevision = writable(0);

export function noteRangePass() {
  rangeRevision.update((n) => n + 1);
}

export const rangeOverview = writable(null);
export const rangeGroups = writable([]);
export const rangePasses = writable([]);
export const rangeSessions = writable([]);
export const rangeBias = writable(null);
export const rangeAIUsage = writable(null);
export const rangeEnabled = writable(true);
export const rangeLoading = writable(false);
export const rangeError = writable('');


function params(extra = {}) {
  const query = new URLSearchParams();
  const aircraft = get(rangeAircraft).trim();
  const weapon = get(rangeWeapon);
  const pilot = get(rangePilot).trim();
  const days = Number(get(rangeDays));
  if (aircraft) query.set('aircraft', aircraft);
  if (weapon) query.set('weapon', weapon);
  if (pilot) query.set('pilot', pilot);
  if (days > 0) query.set('days', String(days));
  for (const [key, value] of Object.entries(extra)) {
    if (value !== undefined && value !== null && value !== '') query.set(key, String(value));
  }
  return query;
}

async function getJSON(path) {
  const response = await fetch(path, { headers: { Accept: 'application/json' } });
  if (!response.ok) throw new Error(`${response.status} ${response.statusText}`);
  return response.json();
}

/** Load every range widget for the current filters. */
export async function loadRange() {
  rangeLoading.set(true);
  rangeError.set('');
  try {
    const base = params();
    const [overview, cep, passes, sessions, bias, ai] = await Promise.all([
      getJSON(`/api/range/overview?${base}`),
      getJSON(`/api/range/cep?${params({ groupBy: 'aircraft' })}`),
      getJSON(`/api/range/passes?${params({ limit: 50 })}`),
      getJSON('/api/range/sessions?limit=20'),
      getJSON(`/api/range/bias?${base}`),
      getJSON(`/api/range/ai/usage?${base}`),
    ]);
    const enabled = overview.enabled !== false;
    rangeEnabled.set(enabled);
    rangeOverview.set(enabled ? overview.overview : null);
    rangeGroups.set(enabled ? (cep.groups ?? []) : []);
    rangePasses.set(enabled ? (passes.passes ?? []) : []);
    rangeSessions.set(enabled ? (sessions.sessions ?? []) : []);
    rangeBias.set(enabled ? bias.bias : null);
    rangeAIUsage.set(enabled ? (ai.usage ?? null) : null);
  } catch (error) {
    rangeError.set(error.message);
  } finally {
    rangeLoading.set(false);
  }
}

/** Ask the backend for the instructor debrief in the current UI language. */
export async function loadDebrief(lang) {
  const query = params({ lang: lang === 'fr' ? 'fr' : 'en' });
  return getJSON(`/api/range/debrief?${query}`);
}

export function resetRangeFilters() {
  rangeAircraft.set('');
  rangeWeapon.set('');
  rangePilot.set('');
  rangeDays.set(30);
}
export const rangeStatus = writable(null);
export const rangeTesting = writable(false);
export const rangeTestResult = writable(null);

/** Listener counters, so the UI can show why a pass did or did not arrive. */
export async function loadRangeStatus() {
  try {
    rangeStatus.set(await getJSON('/api/range/status'));
  } catch {
    rangeStatus.set(null);
  }
}

/** Inject one realistic pass through the whole chain, without DCS. */
export async function simulateRangePass() {
  rangeTesting.set(true);
  rangeTestResult.set(null);
  try {
    const response = await fetch('/api/range/simulate', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify({ kind: 'bomb', skipAi: true }),
    });
    const body = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error(body.error || `${response.status}`);
    rangeTestResult.set(body);
    await loadRange();
    await loadRangeStatus();
  } catch (error) {
    rangeTestResult.set({ error: error.message });
  } finally {
    rangeTesting.set(false);
  }
}
