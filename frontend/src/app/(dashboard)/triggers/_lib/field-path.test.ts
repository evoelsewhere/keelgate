import { readFileSync } from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { FIELD_PATH, pathSegment, placeholderKeys } from './field-path';

/** The table that field_path_test.go of the backend reads too. */
const cases = JSON.parse(
  readFileSync(
    path.join(process.cwd(), '../backend/internal/triggers/testdata/field_paths.json'),
    'utf8',
  ),
) as {
  valid: { path: string }[];
  invalid: string[];
  keys: { key: string; segment: string | null }[];
  templates: { text: string; keys: string[] }[];
};

describe('the field path grammar, held to the cases of the backend', () => {
  it.each(cases.valid.map((c) => c.path))('accepts %s', (name) => {
    expect(FIELD_PATH.test(name)).toBe(true);
  });

  it.each(cases.invalid.map((name) => [JSON.stringify(name), name]))('refuses %s', (_, name) => {
    expect(FIELD_PATH.test(name)).toBe(false);
  });

  it.each(cases.keys)('writes the key $key as $segment', ({ key, segment }) => {
    expect(pathSegment(key) ?? null).toBe(segment);
  });

  it.each(cases.templates)('reads the placeholders of $text', ({ text, keys }) => {
    expect(placeholderKeys(text)).toEqual(keys);
  });
});
