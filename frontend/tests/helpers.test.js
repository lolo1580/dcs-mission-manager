import assert from 'node:assert/strict';
import test from 'node:test';
import { get } from 'svelte/store';

import { scoreMatch } from '../src/lib/commandPalette.js';
import { sortChecklists } from '../src/lib/checklists.js';
import { pickPeriodPilot, pilotKey } from '../src/lib/career.js';
import {
  computeBounds,
  projectPoint,
  interpolateUnit,
  formatClock,
} from '../src/lib/replay.js';
import { persisted } from '../src/lib/prefs.js';
import { rangeRevision, noteRangePass } from '../src/lib/range.js';

test('noteRangePass bumps the range revision', () => {
  const before = get(rangeRevision);
  noteRangePass();
  assert.equal(get(rangeRevision), before + 1);
});

test('scoreMatch prefers an exact substring', () => {
  assert.ok(scoreMatch('f16', 'F-16C Viper') > 0);
  assert.ok(scoreMatch('viper', 'F-16C Viper') > scoreMatch('vpr', 'F-16C Viper'));
  assert.equal(scoreMatch('zzz', 'F-16C Viper'), 0);
  assert.equal(scoreMatch('', 'anything'), 1);
});

test('scoreMatch follows characters in order', () => {
  assert.ok(scoreMatch('f16v', 'F-16C Viper') > 0);
  assert.equal(scoreMatch('v16', 'F-16C Viper'), 0);
});

test('projectPoint maps the bounds corners to the canvas corners', () => {
  const bounds = { minLat: 40, maxLat: 46, minLng: 36, maxLng: 46 };
  const topLeft = projectPoint(46, 36, bounds, 100, 50);
  assert.ok(Math.abs(topLeft.x) < 0.001);
  assert.ok(Math.abs(topLeft.y) < 0.001);
  const bottomRight = projectPoint(40, 46, bounds, 100, 50);
  assert.ok(Math.abs(bottomRight.x - 100) < 0.001);
  assert.ok(Math.abs(bottomRight.y - 50) < 0.001);
  const top = projectPoint(46, 41, bounds, 100, 50);
  const bottom = projectPoint(40, 41, bounds, 100, 50);
  assert.ok(top.y < bottom.y);
});

test('interpolateUnit interpolates position and heading across north', () => {
  const unit = {
    points: [
      { ts: 0, lat: 0, lng: 0, alt: 1000, heading: 350 },
      { ts: 1000, lat: 10, lng: 10, alt: 2000, heading: 10 },
    ],
  };
  const middle = interpolateUnit(unit, 500);
  assert.equal(middle.lat, 5);
  assert.equal(middle.lng, 5);
  assert.equal(middle.alt, 1500);
  assert.ok(Math.abs(middle.heading) < 0.001 || Math.abs(middle.heading - 360) < 0.001);
  assert.equal(interpolateUnit(unit, -100).ts, 0);
  assert.equal(interpolateUnit(unit, 2000).ts, 1000);
  assert.equal(interpolateUnit({ points: [] }, 0), null);
});

test('computeBounds pads a single-point track', () => {
  const bounds = computeBounds([{ points: [{ lat: 45, lng: 40 }] }], []);
  assert.ok(bounds.minLat < 45 && bounds.maxLat > 45);
  assert.ok(bounds.minLng < 40 && bounds.maxLng > 40);
});

test('formatClock uses seconds then hours', () => {
  assert.equal(formatClock(0), '0:00');
  assert.equal(formatClock(65_000), '1:05');
  assert.equal(formatClock(3_665_000), '1:01:05');
});

test('sortChecklists uses explicit positions then recency', () => {
  const list = [
    { uid: 'a', updatedAt: 100 },
    { uid: 'b', updatedAt: 300 },
    { uid: 'c', updatedAt: 200 },
  ];
  assert.deepEqual(sortChecklists(list, []).map((item) => item.uid), ['b', 'c', 'a']);
  const prefs = [
    { uid: 'a', favorite: false, position: 2 },
    { uid: 'b', favorite: true, position: 0 },
    { uid: 'c', favorite: false, position: 1 },
  ];
  assert.deepEqual(sortChecklists(list, prefs).map((item) => item.uid), ['b', 'c', 'a']);
  // A partial order keeps unpositioned cards after the explicit ones.
  assert.deepEqual(
    sortChecklists(list, [{ uid: 'a', favorite: false, position: 0 }]).map((item) => item.uid),
    ['a', 'b', 'c']
  );
});

test('pickPeriodPilot selects an explicit or fallback pilot', () => {
  const pilots = [
    { ucid: '', name: 'Cellar' },
    { ucid: 'u2', name: 'Viper' },
  ];
  assert.equal(pickPeriodPilot(pilots, pilotKey(pilots[1]), 'Laurent Keller').name, 'Viper');
  assert.equal(pickPeriodPilot(pilots, '', 'Viper').name, 'Viper');
  // The DCS logbook name often differs from the recorded pilot: show the first.
  assert.equal(pickPeriodPilot(pilots, '', 'Laurent Keller').name, 'Cellar');
  assert.equal(pickPeriodPilot([], '', 'Laurent Keller'), null);
});

test('persisted falls back to the initial value without localStorage', () => {
  const store = persisted('unit-test-key', 'fallback');
  assert.equal(get(store), 'fallback');
  store.set('changed');
  assert.equal(get(store), 'changed');
});
