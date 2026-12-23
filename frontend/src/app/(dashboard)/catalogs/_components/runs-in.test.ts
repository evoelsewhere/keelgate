import { describe, expect, it } from 'vitest';
import { outsideLine } from './runs-in';

describe('outsideLine', () => {
  it.each([
    [
      ['npx', '-y', '@acme/search-mcp'],
      0,
      'It downloads and runs @acme/search-mcp, which is not part of this plugin.',
    ],
    [['pipx', 'run', 'ruff'], 1, 'It downloads and runs ruff, which is not part of this plugin.'],
    [
      ['node', 'server.js'],
      0,
      'It runs no file of this plugin, so what node does is not shown here.',
    ],
    [['sh', 'hooks/guard.sh'], 1, null],
  ])('%j with %i files of the plugin', (words, files, line) => {
    expect(outsideLine(words, files)).toBe(line);
  });
});
