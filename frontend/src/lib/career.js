/**
 * Career store: the player's own logbook, read from DCS
 * (MissionEditor/logbook.lua) — career totals and a per-airframe breakdown.
 */
import { writable, derived } from 'svelte/store';
import { tNow } from './i18n.js';

/** @type {import('svelte/store').Writable<Array>} */
export const careerPlayers = writable([]);
export const careerCurrent = writable('');
export const careerError = writable('');
export const careerLoading = writable(false);
export const careerPeriod = writable('total');
export const careerDateFrom = writable('');
export const careerDateTo = writable('');

/** Which profile is shown. Defaults to the first returned. */
export const careerIndex = writable(0);

export async function loadCareer() {
  careerLoading.set(true);
  careerError.set('');
  try {
    const res = await fetch('/api/career');
    if (!res.ok) throw new Error(`${res.status}`);
    const body = await res.json();
    careerPlayers.set(body.players ?? []);
    careerCurrent.set(body.currentPlayer ?? '');
  } catch (e) {
    careerError.set(tNow('error.career', { detail: e.message }));
  } finally {
    careerLoading.set(false);
  }
}

/** The profile currently displayed, or null. */
export const careerPlayer = derived(
  [careerPlayers, careerIndex],
  ([$players, $i]) => $players[$i] ?? $players[0] ?? null
);

/** Total flight hours across all the player's airframes. */
export const careerTotalHours = derived(careerPlayer, ($p) => $p?.totalFlightHours ?? 0);

/** Formats flight hours as "420.8 h" or "1 234 h" for large values. */
export function fmtHours(h) {
  if (typeof h !== 'number' || !Number.isFinite(h)) return '—';
  if (h >= 100) return `${Math.round(h).toLocaleString()} h`;
  return `${h.toFixed(1)} h`;
}

/** A short, readable label for a DCS aircraft type. */
export function aircraftLabel(type) {
  return (type || '').replace(/_/g, ' ');
}

/** Stable key for a recorded pilot, including the optional DCS UCID. */
export function pilotKey(pilot) {
  return JSON.stringify([pilot.ucid, pilot.name]);
}

/**
 * Pick the pilot used by a dated career period. The player's explicit choice
 * wins, then the DCS logbook name, then the first recorded pilot. The last
 * fallback is important: the logbook name ("Laurent Keller") is often not the
 * multiplayer name stored in the mission stats ("Cellar"), and without it a
 * period would look empty until the user manually picked a pilot.
 */
export function pickPeriodPilot(pilots, selectedKey, careerName) {
  const list = pilots ?? [];
  return list.find((pilot) => pilotKey(pilot) === selectedKey)
    ?? list.find((pilot) => pilot.name === careerName)
    ?? list[0]
    ?? null;
}
