import { writable } from 'svelte/store';

// Kokoro-FastAPI voice identifiers, grouped by language. The list is also
// exposed as datalist suggestions; a custom identifier can still be typed.
export const KOKORO_VOICES = [
  { id: 'ff_siwis', label: 'Français · ff_siwis' },
  { id: 'af_heart', label: 'English (US) · af_heart' },
  { id: 'af_bella', label: 'English (US) · af_bella' },
  { id: 'am_adam', label: 'English (US) · am_adam' },
  { id: 'am_michael', label: 'English (US) · am_michael' },
  { id: 'bf_emma', label: 'English (UK) · bf_emma' },
  { id: 'bf_isabella', label: 'English (UK) · bf_isabella' },
  { id: 'bm_george', label: 'English (UK) · bm_george' },
  { id: 'bm_lewis', label: 'English (UK) · bm_lewis' },
  { id: 'ef_dora', label: 'Español · ef_dora' },
  { id: 'em_alex', label: 'Español · em_alex' },
  { id: 'if_sara', label: 'Italiano · if_sara' },
  { id: 'im_nicola', label: 'Italiano · im_nicola' },
  { id: 'pf_dora', label: 'Português · pf_dora' },
  { id: 'pm_alex', label: 'Português · pm_alex' },
  { id: 'jf_alpha', label: '日本語 · jf_alpha' },
  { id: 'jm_kumo', label: '日本語 · jm_kumo' },
  { id: 'zf_xiaoxiao', label: '中文 · zf_xiaoxiao' },
  { id: 'zm_yunxi', label: '中文 · zm_yunxi' },
  { id: 'hf_alpha', label: 'हिन्दी · hf_alpha' },
  { id: 'hm_omega', label: 'हिन्दी · hm_omega' },
];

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
