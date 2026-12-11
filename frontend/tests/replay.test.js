import assert from 'node:assert/strict';
import test from 'node:test';

import { coalitionColor, normalizeCoalition } from '../src/lib/replay.js';

// DCS export functions report "Enemies"/"Allies"/"Neutrals"; the wire format and
// the UI use red/blue/neutral. Both spellings must resolve to one side.
test('normalizeCoalition accepts the DCS export spelling', () => {
  assert.equal(normalizeCoalition('Enemies'), 'red');
  assert.equal(normalizeCoalition('Allies'), 'blue');
  assert.equal(normalizeCoalition('Neutrals'), 'neutral');
});

test('normalizeCoalition keeps the documented wire values', () => {
  assert.equal(normalizeCoalition('red'), 'red');
  assert.equal(normalizeCoalition('blue'), 'blue');
  assert.equal(normalizeCoalition('neutral'), 'neutral');
  assert.equal(normalizeCoalition(''), '');
});

test('coalitionColor colours a legacy ownship as its real side', () => {
  assert.equal(coalitionColor('Enemies'), coalitionColor('red'));
  assert.equal(coalitionColor('Allies'), coalitionColor('blue'));
  assert.notEqual(coalitionColor('Enemies'), coalitionColor(''));
});
