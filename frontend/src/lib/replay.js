/**
 * Replay helpers: mission-track projection, timeline interpolation and unit
 * colours. Kept free of Svelte and the DOM so they can be tested with Node's
 * built-in test runner.
 */
import { writable } from 'svelte/store';

/** Mission selected from the Flights page before navigating to Replay. */
export const replayMission = writable(0);

const EARTH_RADIUS_KM = 6371;

/** Mercator northing, in radians, used to keep tracks readable at high latitudes. */
export function mercatorY(lat) {
  const clamped = Math.max(-85, Math.min(85, lat));
  return Math.log(Math.tan(Math.PI / 4 + (clamped * Math.PI) / 360));
}

/**
 * Bounds of a set of tracks and losses, with a margin so points on the edge are
 * not clipped by the canvas.
 */
export function computeBounds(units, losses = [], margin = 0.08) {
  let minLat = Infinity;
  let maxLat = -Infinity;
  let minLng = Infinity;
  let maxLng = -Infinity;
  const add = (lat, lng) => {
    if (!Number.isFinite(lat) || !Number.isFinite(lng)) return;
    minLat = Math.min(minLat, lat);
    maxLat = Math.max(maxLat, lat);
    minLng = Math.min(minLng, lng);
    maxLng = Math.max(maxLng, lng);
  };
  for (const unit of units) for (const point of unit.points ?? []) add(point.lat, point.lng);
  for (const loss of losses) add(loss.lat, loss.lng);
  if (!Number.isFinite(minLat) || !Number.isFinite(minLng)) {
    return { minLat: 40, maxLat: 46, minLng: 36, maxLng: 46 };
  }
  // A single point or a perfectly straight segment still needs a box.
  if (maxLat - minLat < 0.05) {
    minLat -= 0.025;
    maxLat += 0.025;
  }
  if (maxLng - minLng < 0.05) {
    minLng -= 0.025;
    maxLng += 0.025;
  }
  const latPad = (maxLat - minLat) * margin;
  const lngPad = (maxLng - minLng) * margin;
  return {
    minLat: minLat - latPad,
    maxLat: maxLat + latPad,
    minLng: minLng - lngPad,
    maxLng: maxLng + lngPad,
  };
}

/** Project a geographic point into canvas pixels (y grows downwards). */
export function projectPoint(lat, lng, bounds, width, height) {
  const top = mercatorY(bounds.maxLat);
  const bottom = mercatorY(bounds.minLat);
  const x = ((lng - bounds.minLng) / (bounds.maxLng - bounds.minLng || 1)) * width;
  const y = ((top - mercatorY(lat)) / (top - bottom || 1)) * height;
  return { x, y };
}

/** Approximate ground distance covered by one degree of longitude, in km. */
export function longitudeKm(lat) {
  return (Math.PI / 180) * EARTH_RADIUS_KM * Math.cos((lat * Math.PI) / 180);
}

/** Interpolate a unit position at an absolute timestamp (ms). */
export function interpolateUnit(unit, timestamp) {
  const points = unit?.points ?? [];
  if (points.length === 0) return null;
  if (timestamp <= points[0].ts) return points[0];
  if (timestamp >= points[points.length - 1].ts) return points[points.length - 1];

  let low = 0;
  let high = points.length - 1;
  while (low + 1 < high) {
    const middle = (low + high) >> 1;
    if (points[middle].ts <= timestamp) low = middle;
    else high = middle;
  }
  const a = points[low];
  const b = points[high];
  const span = b.ts - a.ts;
  const ratio = span > 0 ? (timestamp - a.ts) / span : 0;
  // Interpolate the longitude on the short arc so a track crossing the
  // antimeridian does not draw a line around the world.
  let lngA = a.lng;
  let lngB = b.lng;
  if (lngB - lngA > 180) lngA += 360;
  if (lngA - lngB > 180) lngB += 360;
  const lng = lngA + (lngB - lngA) * ratio;
  return {
    ts: timestamp,
    lat: a.lat + (b.lat - a.lat) * ratio,
    lng: ((lng + 540) % 360) - 180,
    alt: (a.alt ?? 0) + ((b.alt ?? 0) - (a.alt ?? 0)) * ratio,
    heading: interpolateAngle(a.heading ?? 0, b.heading ?? 0, ratio),
  };
}

function interpolateAngle(a, b, ratio) {
  let delta = ((b - a + 540) % 360) - 180;
  return (a + delta * ratio + 360) % 360;
}

/** Human-readable mission time (mm:ss, or h:mm:ss above one hour). */
export function formatClock(ms) {
  const total = Math.max(0, Math.round(ms / 1000));
  const hours = Math.floor(total / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const seconds = total % 60;
  if (hours > 0) return `${hours}:${String(minutes).padStart(2, '0')}:${String(seconds).padStart(2, '0')}`;
  return `${minutes}:${String(seconds).padStart(2, '0')}`;
}

/** Feet, the unit DCS players read in the cockpit. */
export function formatAltitude(metres) {
  const feet = Math.round((metres ?? 0) * 3.28084);
  return `${feet.toLocaleString('en-US')} ft`;
}

export function formatHeading(degrees) {
  const rounded = Math.round(degrees ?? 0) % 360;
  return `${String(rounded).padStart(3, '0')}°`;
}

export function unitLabel(unit) {
  return unit?.name || unit?.type || unit?.unitId || '?';
}

/** Canonical coalition name: DCS export reports Enemies/Allies/Neutrals. */
export function normalizeCoalition(coalition) {
  switch (String(coalition ?? '').trim().toLowerCase()) {
    case 'enemies':
    case 'red':
    case '1':
      return 'red';
    case 'allies':
    case 'blue':
    case '2':
      return 'blue';
    case 'neutrals':
    case 'neutral':
    case '0':
      return 'neutral';
    default:
      return String(coalition ?? '').trim().toLowerCase();
  }
}

export function coalitionColor(coalition) {
  switch (normalizeCoalition(coalition)) {
    case 'blue':
      return '#5aa9ff';
    case 'red':
      return '#ff6b6b';
    case 'neutral':
      return '#9da7b3';
    default:
      return '#d6b25e';
  }
}

/** Total duration of a track in milliseconds. */
export function trackDuration(track) {
  if (!track) return 0;
  return Math.max(0, (track.to ?? 0) - (track.from ?? 0));
}
