import { writable } from 'svelte/store';

// Kokoro-FastAPI voice identifiers, grouped by language for the Settings
// selector. A custom identifier can still be entered in the companion field.
export const KOKORO_VOICE_GROUPS = [
  {
    label: 'Anglais US — Femmes',
    voices: [
      { id: 'af_heart', label: 'af_heart — chaleureuse' },
      { id: 'af_bella', label: 'af_bella — claire' },
      { id: 'af_nicole', label: 'af_nicole — douce' },
      { id: 'af_sarah', label: 'af_sarah — posée' },
      { id: 'af_sky', label: 'af_sky — jeune' },
      { id: 'af_nova', label: 'af_nova — dynamique' },
      { id: 'af_jessica', label: 'af_jessica — expressive' },
      { id: 'af_kore', label: 'af_kore — neutre' },
      { id: 'af_alloy', label: 'af_alloy — douce' },
      { id: 'af_aoede', label: 'af_aoede — chantante' },
      { id: 'af_river', label: 'af_river — calme' },
    ],
  },
  {
    label: 'Anglais US — Hommes',
    voices: [
      { id: 'am_adam', label: 'am_adam — grave' },
      { id: 'am_michael', label: 'am_michael — posée' },
      { id: 'am_onyx', label: 'am_onyx — profonde' },
      { id: 'am_liam', label: 'am_liam — claire' },
      { id: 'am_eric', label: 'am_eric — neutre' },
      { id: 'am_echo', label: 'am_echo — résonnante' },
      { id: 'am_fenrir', label: 'am_fenrir — énergique' },
      { id: 'am_puck', label: 'am_puck — légère' },
      { id: 'am_santa', label: 'am_santa — chaleureuse' },
    ],
  },
  {
    label: 'Anglais UK — Femmes',
    voices: [
      { id: 'bf_emma', label: 'bf_emma — posée' },
      { id: 'bf_isabella', label: 'bf_isabella — claire' },
      { id: 'bf_lily', label: 'bf_lily — douce' },
      { id: 'bf_alice', label: 'bf_alice — légère' },
    ],
  },
  {
    label: 'Anglais UK — Hommes',
    voices: [
      { id: 'bm_george', label: 'bm_george — grave' },
      { id: 'bm_lewis', label: 'bm_lewis — posée' },
      { id: 'bm_daniel', label: 'bm_daniel — claire' },
      { id: 'bm_fable', label: 'bm_fable — narrative' },
    ],
  },
];

export const KOKORO_VOICE_IDS = new Set(
  KOKORO_VOICE_GROUPS.flatMap((group) => group.voices.map((voice) => voice.id)),
);

export const srsSettings = writable(null);
export const srsStatus = writable(null);
export const srsSaving = writable(false);
export const srsError = writable('');
export const srsSaved = writable(false);

async function json(path, options) {
  const response = await fetch(path, {
    headers: { Accept: 'application/json', ...(options?.body ? { 'Content-Type': 'application/json' } : {}) },
    ...options,
  });
  if (!response.ok) throw new Error(`${response.status} ${response.statusText}`);
  return response.json();
}

export async function loadSRSSettings() {
  srsError.set('');
  try {
    const body = await json('/api/srs/settings');
    srsSettings.set(body.settings ?? null);
    srsStatus.set(body.status ?? null);
  } catch (error) {
    srsError.set(error.message);
  }
}

export async function saveSRSSettings(settings) {
  srsSaving.set(true);
  srsError.set('');
  srsSaved.set(false);
  try {
    const body = await json('/api/srs/settings', {
      method: 'PUT',
      body: JSON.stringify(settings),
    });
    srsSettings.set(body.settings ?? settings);
    srsStatus.set(body.status ?? null);
    srsSaved.set(true);
    window.setTimeout(() => srsSaved.set(false), 4000);
    return true;
  } catch (error) {
    srsError.set(error.message);
    return false;
  } finally {
    srsSaving.set(false);
  }
}

export async function simulateRange(kind, bypassSrs) {
  const response = await fetch('/api/range/simulate', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
    body: JSON.stringify({ kind, bypassSrs }),
  });
  const text = await response.text();
  let body;
  try {
    body = text ? JSON.parse(text) : {};
  } catch {
    body = { error: text };
  }
  if (!response.ok) throw new Error(body.error || `${response.status} ${response.statusText}`);
  return body;
}

export async function testSRSAnnouncement() {
  srsError.set('');
  try {
    await json('/api/srs/test', {
      method: 'POST',
      body: JSON.stringify({ text: 'DCS Manager, test radio, five by five.' }),
    });
  } catch (error) {
    srsError.set(error.message);
  }
}
