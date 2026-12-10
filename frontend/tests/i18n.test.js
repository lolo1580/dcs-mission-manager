import assert from 'node:assert/strict';
import test from 'node:test';

import { DICTS, translate } from '../src/lib/i18n.js';

// A missing French string silently falls back to English, which hides the gap
// from everyone reading the French UI. Keep the two dictionaries aligned.
test('English and French dictionaries define the same keys', () => {
  const en = Object.keys(DICTS.en).sort();
  const fr = Object.keys(DICTS.fr).sort();
  assert.deepEqual(fr, en);
});

test('no dictionary entry is empty', () => {
  for (const [locale, dict] of Object.entries(DICTS)) {
    for (const [key, value] of Object.entries(dict)) {
      assert.equal(typeof value, 'string', `${locale}.${key} must be a string`);
      assert.ok(value.trim().length > 0, `${locale}.${key} must not be empty`);
    }
  }
});

test('placeholders are identical in both languages', () => {
  const placeholders = (text) => [...text.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort();
  for (const key of Object.keys(DICTS.en)) {
    assert.deepEqual(
      placeholders(DICTS.fr[key]),
      placeholders(DICTS.en[key]),
      `placeholder mismatch for ${key}`,
    );
  }
});

test('unknown keys fall back to the key instead of throwing', () => {
  assert.equal(translate('fr', 'does.not.exist'), 'does.not.exist');
});
