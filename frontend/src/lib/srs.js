import { writable } from 'svelte/store';

// Kokoro-FastAPI voice identifiers, grouped by language for the Settings
// selector. A custom identifier can still be entered in the companion field.
export const KOKORO_VOICE_GROUPS = [
  { label: 'Français', voices: [{ id: 'ff_siwis', label: 'ff_siwis' }] },
  {
    label: 'English (US)',
    voices: [
      { id: 'af_heart', label: 'af_heart' },
      { id: 'af_bella', label: 'af_bella' },
      { id: 'am_adam', label: 'am_adam' },
      { id: 'am_michael', label: 'am_michael' },
    ],
  },
  {
    label: 'English (UK)',
    voices: [
      { id: 'bf_emma', label: 'bf_emma' },
      { id: 'bf_isabella', label: 'bf_isabella' },
      { id: 'bm_george', label: 'bm_george' },
      { id: 'bm_lewis', label: 'bm_lewis' },
    ],
  },
  { label: 'Español', voices: [{ id: 'ef_dora', label: 'ef_dora' }, { id: 'em_alex', label: 'em_alex' }] },
  { label: 'Italiano', voices: [{ id: 'if_sara', label: 'if_sara' }, { id: 'im_nicola', label: 'im_nicola' }] },
  { label: 'Português', voices: [{ id: 'pf_dora', label: 'pf_dora' }, { id: 'pm_alex', label: 'pm_alex' }] },
  { label: '日本語', voices: [{ id: 'jf_alpha', label: 'jf_alpha' }, { id: 'jm_kumo', label: 'jm_kumo' }] },
  { label: '中文', voices: [{ id: 'zf_xiaoxiao', label: 'zf_xiaoxiao' }, { id: 'zm_yunxi', label: 'zm_yunxi' }] },
  { label: 'हिन्दी', voices: [{ id: 'hf_alpha', label: 'hf_alpha' }, { id: 'hm_omega', label: 'hm_omega' }] },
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
  } catch (error) {
    srsError.set(error.message);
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
