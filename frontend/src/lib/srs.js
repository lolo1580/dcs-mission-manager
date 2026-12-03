import { writable } from 'svelte/store';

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
