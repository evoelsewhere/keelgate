// @vitest-environment node
import { readFileSync, realpathSync } from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';

const root = path.resolve(__dirname, '../..');
const hades = path.join(root, 'src/packages/hades');
const radix = Object.keys(
  (
    JSON.parse(readFileSync(path.join(root, 'package.json'), 'utf8')) as {
      dependencies: Record<string, string>;
    }
  ).dependencies,
).filter((name) => name.startsWith('@radix-ui/'));

describe('Radix packages', () => {
  // Two copies keep two lists of open layers: a dialog opened from a menu then leaves the page
  // taking no clicks. A version bump must move the app and Hades together.
  it.each(radix)('%s is the same copy for the app and for Hades', (name) => {
    const copy = (from: string) => realpathSync(path.join(from, 'node_modules', name));
    expect(copy(hades)).toBe(copy(root));
  });
});
