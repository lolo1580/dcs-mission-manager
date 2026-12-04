import { get, writable } from 'svelte/store';
import { persisted } from './prefs.js';

export const landingDays = persisted('landing.days', 90);
export const landingAirfield = persisted('landing.airfield', '');
export const landingOverview = writable(null);
export const landingRecent = writable([]);
export const landingLatest = writable(null);
export const landingEnabled = writable(true);
export const landingLoading = writable(false);
export const landingError = writable('');
export const landingSimulation = writable(null);
export const landingSimulating = writable(false);

function params(extra = {}) {
  const query = new URLSearchParams();
  const days = Number(get(landingDays));
  const airfield = get(landingAirfield).trim();
  if (days > 0) query.set('days', String(days));
  if (airfield) query.set('airfield', airfield);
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

export async function loadLandings() {
  landingLoading.set(true);
  landingError.set('');
  try {
    const [overview, recent] = await Promise.all([
      getJSON(`/api/landing/overview?${params()}`),
      getJSON(`/api/landing/recent?${params({ limit: 100 })}`),
    ]);
    const enabled = overview.enabled !== false;
    landingEnabled.set(enabled);
    landingOverview.set(enabled ? overview.overview : null);
    landingRecent.set(enabled ? (recent.landings ?? []) : []);
    landingLatest.set(enabled ? (recent.latest ?? null) : null);
  } catch (error) {
    landingError.set(error.message);
  } finally {
    landingLoading.set(false);
  }
}

export async function simulateLanding(values = {}) {
  landingSimulating.set(true);
  landingError.set('');
  landingSimulation.set(null);
  try {
    const response = await fetch('/api/landing/simulate', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify(values),
    });
    const text = await response.text();
    const body = text ? JSON.parse(text) : {};
    if (!response.ok) throw new Error(body.error || `${response.status}`);
    landingSimulation.set(body);
    await loadLandings();
  } catch (error) {
    landingError.set(error.message);
  } finally {
    landingSimulating.set(false);
  }
}

export function resetLandingFilters() {
  landingDays.set(90);
  landingAirfield.set('');
}
