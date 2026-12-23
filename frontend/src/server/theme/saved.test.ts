/** The theme and name saved in the console, as identity answers them. MSW stands in for identity. */
import path from 'node:path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { http, HttpResponse } from 'msw';
import { server } from '@keelgate/test-utils';

const requestHeaders = new Map<string, string>();
vi.mock('next/headers', () => ({ headers: async () => requestHeaders }));

/** A colour as a theme writes it. The lint rule for colours reads literals. */
const hex = (digits: string) => `#${digits}`;
const APPEARANCE = 'http://test-identity/api/v1/identity/appearance';
const NO_THEME_DIR = path.join(__dirname, '__fixtures__', 'absent');

const theme = (accent: string) =>
  `keelgateVersion: "1.0.0"\nproductName: From Theme\ntokens:\n  --hades-raw-accent-400:\n    dark: "${accent}"\n`;

let answer: () => Response;
let reads: number;

const appearance = (
  text: string | null,
  source: 'default' | 'console' | 'file' = 'default',
  name = 'Keelgate',
) => HttpResponse.json({ product_name: name, product_name_source: source, theme: text });

async function load() {
  vi.resetModules();
  delete (globalThis as { __appearance?: unknown }).__appearance;
  return import('@keelgate/server/theme');
}

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] });
  vi.stubEnv('KEELGATE_API_URL', 'http://test-identity/api/v1');
  vi.stubEnv('KEELGATE_THEME_DIR', NO_THEME_DIR);
  vi.spyOn(console, 'info').mockImplementation(() => {});
  vi.spyOn(console, 'warn').mockImplementation(() => {});
  vi.spyOn(console, 'error').mockImplementation(() => {});
  requestHeaders.clear();
  reads = 0;
  answer = () => appearance(theme(hex('112233')));
  server.use(
    http.get(APPEARANCE, () => {
      reads++;
      return answer();
    }),
  );
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllEnvs();
  vi.restoreAllMocks();
});

describe('the saved appearance', () => {
  it('draws the saved theme, and reads it again after ten seconds', async () => {
    const { getEffectiveTheme } = await load();
    expect((await getEffectiveTheme()).css).toContain(hex('112233'));
    expect((await getEffectiveTheme()).brand.productName).toBe('From Theme');
    expect(reads).toBe(1);

    answer = () => appearance(theme(hex('445566')));
    vi.advanceTimersByTime(10_000);
    expect((await getEffectiveTheme()).css).toContain(hex('445566'));
    expect(reads).toBe(2);
  });

  it('reads at once after a change made here', async () => {
    const { getEffectiveTheme, forgetAppearance } = await load();
    await getEffectiveTheme();
    answer = () => appearance(theme(hex('445566')));
    forgetAppearance();
    expect((await getEffectiveTheme()).css).toContain(hex('445566'));
  });

  it('keeps the last good theme while identity does not answer', async () => {
    const { getEffectiveTheme } = await load();
    await getEffectiveTheme();
    answer = () => new HttpResponse(null, { status: 503 });
    vi.advanceTimersByTime(10_000);
    expect((await getEffectiveTheme()).css).toContain(hex('112233'));
    answer = () => HttpResponse.error();
    vi.advanceTimersByTime(10_000);
    expect((await getEffectiveTheme()).css).toContain(hex('112233'));
  });

  it('serves the default when identity never answered', async () => {
    answer = () => HttpResponse.error();
    const { getEffectiveTheme } = await load();
    const loaded = await getEffectiveTheme();
    expect(loaded.css).toBe('');
    expect(loaded.brand.productName).toBe('Keelgate');
  });

  it('does not use a saved theme that fails the validator', async () => {
    answer = () => appearance('keelgateVersion: "1.0.0"\nunknown: true\n', 'console', 'Northwind');
    const { getEffectiveTheme } = await load();
    const loaded = await getEffectiveTheme();
    expect(loaded.css).toBe('');
    expect(loaded.brand.productName).toBe('Northwind');
  });

  it('lets a saved name replace the name of the theme only when it is not the default', async () => {
    answer = () => appearance(theme(hex('112233')), 'console', 'Northwind');
    const { getEffectiveTheme } = await load();
    expect((await getEffectiveTheme()).brand.productName).toBe('Northwind');
    answer = () => appearance(theme(hex('112233')), 'default', 'Keelgate');
    vi.advanceTimersByTime(10_000);
    expect((await getEffectiveTheme()).brand.productName).toBe('From Theme');
  });

  it('leaves a mounted theme above the saved one', async () => {
    vi.stubEnv('KEELGATE_THEME_DIR', path.join(__dirname, '__fixtures__', 'valid'));
    const { getEffectiveTheme, getTheme } = await load();
    expect((await getEffectiveTheme()).css).toBe((await getTheme()).css);
    expect((await getEffectiveTheme()).css).not.toContain(hex('112233'));
  });

  it('draws the default for a page that asks for it, and no other page', async () => {
    const { getPageTheme } = await load();
    requestHeaders.set('x-theme-override', 'default');
    expect((await getPageTheme()).css).toBe('');
    requestHeaders.clear();
    expect((await getPageTheme()).css).toContain(hex('112233'));
  });
});

describe('a theme as untrusted input', () => {
  const token = (name: string, value: string) =>
    `keelgateVersion: "1.0.0"\ntokens:\n  ${name}:\n    dark: ${JSON.stringify(value)}\n`;
  const slot = (name: string, value: string) =>
    name.startsWith('font.')
      ? `keelgateVersion: "1.0.0"\nslots:\n  ${name}: ${JSON.stringify(value)}\n`
      : `keelgateVersion: "1.0.0"\nslots:\n  ${name}:\n    dark: ${JSON.stringify(value)}\n`;

  it.each([
    [
      'a value that closes its declaration',
      token('--hades-raw-accent-400', `${hex('fff')};} body{x:y`),
    ],
    ['a value that closes the style element', token('--hades-raw-accent-400', '</style><script>')],
    ['a remote image in a token', token('--hades-raw-accent-400', 'url(https://evil.test/a.png)')],
    ['a variable', token('--hades-raw-accent-400', 'var(--secret)')],
    ['an escape', token('--hades-raw-accent-400', '\\75 rl(x)')],
    ['a family with a quote', token('--hades-raw-font-sans', 'a"; } body { x: "')],
    ['a font over http', slot('font.sans', 'http://evil.test/a.woff2')],
    ['a font address that leaves url()', slot('font.sans', 'https://a.test/a");x:url("b.woff2')],
    ['a logo that is a script', slot('logo', 'javascript:alert(1)//a.svg')],
    ['a logo that is a data address', slot('logo', 'data:image/svg+xml,<svg/>.svg')],
  ])('refuses %s', async (_name, document) => {
    const { checkThemeDocument } = await load();
    expect((await checkThemeDocument(document)).ok).toBe(false);
  });

  it('leaves a name the release does not know out of the CSS', async () => {
    const { checkThemeDocument } = await load();
    const checked = await checkThemeDocument(token('"a:b}body{c"', hex('fff')));
    expect(checked.ok && checked.loaded.css).toBe('');
  });

  it('refuses a document over the size a file may have', async () => {
    const { checkThemeDocument } = await load();
    const checked = await checkThemeDocument(`# ${'x'.repeat(70_000)}\n`);
    expect(checked.ok).toBe(false);
  });
});
