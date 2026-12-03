import { readFileSync, readdirSync } from 'node:fs';

import { describe, expect, it } from 'vitest';

import { KINDS, MAX_PRIORITY, MIN_PRIORITY, TAGS_FOR } from './form';
import { STATUS_KEYS } from './status';

// A text the page draws is looked up by key at run time, so a key that is not
// in the locale shows as the key itself and nothing fails. These tests find
// that here: every key the sources use is in en.json, and every key en.json has
// is used, so an edit of one cannot be forgotten in the other.

const locale = JSON.parse(
  readFileSync(new URL('./locales/en.json', import.meta.url), 'utf8'),
) as Record<string, string>;

const sources = readdirSync(new URL('.', import.meta.url))
  .filter((f) => /\.(svelte|ts)$/.test(f) && !f.endsWith('.test.ts'))
  .map((f) => readFileSync(new URL(`./${f}`, import.meta.url), 'utf8'))
  .join('\n');

const keys = Object.keys(locale).filter((k) => !k.startsWith('_meta'));

// Keys written out in full: t('ntfy.x') and t(`ntfy.x`).
const written = new Set(
  [...sources.matchAll(/\bt\(\s*['`](ntfy\.[A-Za-z0-9_.-]+)['`]/g)].map(
    (m) => m[1] ?? '',
  ),
);

// Keys built from a value, with every value each can have.
const built = new Set<string>();
for (const kind of KINDS) {
  built.add(`ntfy.kind.${kind}`);
  built.add(`ntfy.kind.${kind}.switch`);
}
for (const tags of Object.values(TAGS_FOR))
  for (const tag of tags) built.add(`ntfy.tag.${tag}`);
for (let level = MIN_PRIORITY; level <= MAX_PRIORITY; level++)
  built.add(`ntfy.priority.${String(level)}`);
for (const image of ['none', 'thumbnail', 'camera']) {
  built.add(`ntfy.image.${image}`);
}
for (const image of ['thumbnail', 'camera'])
  built.add(`ntfy.image.sample.${image}`);
for (const group of ['prints', 'problems']) built.add(`ntfy.group.${group}`);
for (const key of STATUS_KEYS) built.add(key);

describe('the texts of the page', () => {
  it('are all in the locale', () => {
    for (const key of [...written, ...built])
      expect(locale, key).toHaveProperty([key]);
  });

  it('are all used', () => {
    for (const key of keys)
      expect(written.has(key) || built.has(key), key).toBe(true);
  });

  it('are the module’s own, under its prefix', () => {
    for (const key of keys) expect(key.startsWith('ntfy.'), key).toBe(true);
  });

  it('have the same {placeholders} where one text is used with values', () => {
    for (const [key, text] of Object.entries(locale)) {
      // A brace pair that is not a placeholder would be sent to the user as is.
      const braces = text.match(/[{}]/g)?.length ?? 0;
      const placeholders = text.match(/\{[a-z_]+\}/g)?.length ?? 0;
      // The tag texts name tags in braces on purpose and are the only ones.
      if (!key.startsWith('ntfy.messages.timezone.hint'))
        expect(braces, key).toBe(placeholders * 2);
    }
  });
});
