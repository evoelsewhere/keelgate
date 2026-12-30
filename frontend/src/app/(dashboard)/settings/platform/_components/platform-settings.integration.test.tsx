/** Integration tests for the platform settings page, with the BFF served by MSW. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { fmtDate, localTimeZone } from '@keelgate/utils/format';
import type { PlatformSettingsView } from '../_types';
import {
  CHANGED_SETTINGS,
  DEFAULT_SETTINGS,
  NO_PAUSE,
  PALE_THEME,
  THEME_DOCUMENT,
  fromFile,
  view,
  withTheme,
} from './platform-settings-mock-data';
import { PlatformSettingsPage } from './platform-settings-page';
import {
  MOCK_SIZE_REPORT,
  MOCK_SOFTWARE,
} from '../../../environments/_components/software-mock-data';
import { paletteTokens } from './theme-colours';
import { readTheme } from './theme-document';

const refresh = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ refresh }) }));

const SCOPES = ['platform:settings:read', 'platform:settings:write'];
let writes: { method: string; key: string; body: unknown }[];

function serve(data: PlatformSettingsView = view(CHANGED_SETTINGS)) {
  server.use(
    http.get('/api/platform-settings', () => HttpResponse.json({ data })),
    http.get('/api/run-pause', () => HttpResponse.json({ data: NO_PAUSE })),
    http.get('/api/environment-sizes', () => HttpResponse.json({ data: MOCK_SIZE_REPORT })),
    http.get('/api/environment-software', () => HttpResponse.json({ data: MOCK_SOFTWARE })),
    http.put('/api/platform-settings/:key', async ({ request, params }) => {
      writes.push({ method: 'PUT', key: String(params.key), body: await request.json() });
      return HttpResponse.json({ data: {} });
    }),
    http.delete('/api/platform-settings/:key', ({ params }) => {
      writes.push({ method: 'DELETE', key: String(params.key), body: null });
      return HttpResponse.json({ data: {} });
    }),
  );
}

const show = (scopes = SCOPES) => renderWithProviders(<PlatformSettingsPage />, { scopes });
const card = async (name: string) => within(await screen.findByRole('region', { name }));

beforeEach(() => {
  writes = [];
  refresh.mockClear();
});

describe('platform settings page', () => {
  it('saves one setting on its own, with the version it showed', async () => {
    serve();
    show();
    const name = await card('Product name');
    const input = name.getByRole('textbox', { name: 'Name' });
    await userEvent.clear(input);
    await userEvent.type(input, 'Acme');
    await userEvent.click(name.getByRole('button', { name: 'Save name' }));
    await waitFor(() => expect(name.getByRole('status')).toHaveTextContent('Saved.'));
    expect(writes).toEqual([
      { method: 'PUT', key: 'product_name', body: { value: 'Acme', version: 2 } },
    ]);
  });

  it('asks before events are deleted and says how many days remain', async () => {
    serve();
    show();
    const retention = await card('Days events are kept');
    const input = retention.getByRole('spinbutton', { name: 'Days' });
    await userEvent.clear(input);
    await userEvent.type(input, '7');
    await userEvent.click(retention.getByRole('button', { name: 'Save days' }));
    const dialog = await screen.findByRole('dialog');
    expect(dialog).toHaveTextContent(
      'Only the events of the last 7 days remain, instead of 90 days',
    );
    expect(writes).toEqual([]);
    await userEvent.click(within(dialog).getByRole('button', { name: 'Keep 7 days' }));
    await waitFor(() => expect(writes).toHaveLength(1));
    expect(writes[0]!.body).toEqual({ value: 7, version: 3 });
  });

  it('asks as well when the default keeps events for less time', async () => {
    serve();
    show();
    const retention = await card('Days events are kept');
    await userEvent.click(retention.getByRole('button', { name: 'Restore default days' }));
    const dialog = await screen.findByRole('dialog');
    expect(writes).toEqual([]);
    await userEvent.click(within(dialog).getByRole('button', { name: 'Keep 30 days' }));
    await waitFor(() => expect(writes).toMatchObject([{ method: 'DELETE' }]));
  });

  it('saves more days without asking', async () => {
    serve(view(DEFAULT_SETTINGS));
    show();
    const retention = await card('Days events are kept');
    const input = retention.getByRole('spinbutton', { name: 'Days' });
    await userEvent.clear(input);
    await userEvent.type(input, '60');
    await userEvent.click(retention.getByRole('button', { name: 'Save days' }));
    await waitFor(() => expect(writes).toHaveLength(1));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('asks before the messages of old runs are deleted, and says which and that it is for good', async () => {
    serve(view(DEFAULT_SETTINGS));
    show();
    const records = await card('Messages and events of old runs');
    expect(records.getByText('Default: kept for good')).toBeInTheDocument();
    expect(records.queryByRole('spinbutton')).not.toBeInTheDocument();
    expect(records.getByRole('button', { name: 'Save' })).toBeDisabled();
    await userEvent.click(
      records.getByRole('checkbox', { name: 'Delete them some days after a run ends' }),
    );
    const input = records.getByRole('spinbutton', { name: 'Days after the end of a run' });
    await userEvent.clear(input);
    await userEvent.type(input, '6');
    expect(records.getByRole('button', { name: 'Save' })).toBeDisabled();
    expect(records.getByText('Enter a whole number from 7 to 3650.')).toBeInTheDocument();
    await userEvent.clear(input);
    await userEvent.type(input, '30');
    await userEvent.click(records.getByRole('button', { name: 'Save' }));
    const dialog = await screen.findByRole('dialog');
    const before = fmtDate(new Date(Date.now() - 30 * 86_400_000).toISOString(), localTimeZone());
    expect(dialog).toHaveTextContent(`every run that ended before ${before} loses its messages`);
    expect(dialog).toHaveTextContent('This cannot be undone.');
    expect(writes).toEqual([]);
    await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    expect(writes).toEqual([]);
    await userEvent.click(records.getByRole('button', { name: 'Save' }));
    await userEvent.click(await screen.findByRole('button', { name: 'Delete after 30 days' }));
    await waitFor(() =>
      expect(writes).toEqual([
        { method: 'PUT', key: 'run_record_days', body: { value: 30, version: 0 } },
      ]),
    );
  });

  it('asks as well for fewer days, and keeps longer or for good at once', async () => {
    serve();
    show();
    const records = await card('Messages and events of old runs');
    const input = records.getByRole('spinbutton');
    expect(input).toHaveValue(180);
    const save = async (days: string) => {
      await userEvent.clear(input);
      await userEvent.type(input, days);
      await userEvent.click(records.getByRole('button', { name: 'Save' }));
    };
    await save('60');
    await userEvent.click(
      within(await screen.findByRole('dialog')).getByRole('button', { name: 'Cancel' }),
    );
    expect(writes).toEqual([]);
    await save('365');
    await waitFor(() => expect(writes).toHaveLength(1));
    await waitFor(() => expect(records.getByRole('checkbox')).toBeEnabled());
    await userEvent.click(records.getByRole('checkbox'));
    await userEvent.click(records.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(writes).toHaveLength(2));
    expect(writes.map((w) => w.body)).toEqual([
      { value: 365, version: 1 },
      { value: 0, version: 1 },
    ]);
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('shows the days of old runs from a file as read-only', async () => {
    serve(view(fromFile('run_record_days')));
    show();
    const records = await card('Messages and events of old runs');
    expect(records.getByRole('checkbox')).toBeDisabled();
    expect(records.getByRole('spinbutton')).toHaveAttribute('readonly');
    expect(records.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument();
  });

  it('shows a value of a file as read-only and says so', async () => {
    serve(view(fromFile('product_name')));
    show();
    const name = await card('Product name');
    expect(name.getByRole('textbox', { name: 'Name' })).toHaveAttribute('readonly');
    expect(name.getByText(/set in a configuration file/)).toBeInTheDocument();
    expect(name.queryByRole('button')).not.toBeInTheDocument();
  });

  it('offers no change without the write scope', async () => {
    serve();
    show(['platform:settings:read']);
    const sizes = await card('Environment sizes');
    expect(sizes.queryByRole('button')).not.toBeInTheDocument();
  });

  it('explains once that another organization manages the platform', async () => {
    server.use(
      http.get('/api/platform-settings', () =>
        HttpResponse.json({ code: 'not_platform_tenant', message: 'no' }, { status: 403 }),
      ),
    );
    show();
    expect(await screen.findByText(/spec.managesPlatform: true/)).toBeInTheDocument();
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
  });

  describe('the last backup', () => {
    const HOUR = 60 * 60 * 1000;
    const ago = (ms: number) => ({ at: new Date(Date.now() - ms).toISOString() });

    it.each([
      ['fresh', ago(6 * HOUR), /^Last backup: 6h ago/, false],
      ['just within 2 days', ago(47 * HOUR), /^Last backup: 1d ago/, false],
      ['old', ago(3 * 24 * HOUR), /^The last backup is more than 2 days old: 3d ago/, true],
      ['unreadable', { at: null }, /^It cannot be read when the last backup was made/, true],
    ])('%s', async (_name, last_backup, words, warns) => {
      serve(view(CHANGED_SETTINGS, { last_backup }));
      show();
      await card('Product name');
      const alert = screen.queryByRole('alert');
      if (warns) expect(alert).toHaveTextContent(words);
      else {
        expect(alert).not.toBeInTheDocument();
        expect(screen.getByText(words)).toBeInTheDocument();
      }
    });

    it('says nothing where no backup was made', async () => {
      serve();
      show();
      await card('Product name');
      expect(screen.queryByText(/backup/i)).not.toBeInTheDocument();
    });
  });

  it('keeps what the server refused on screen with the current value', async () => {
    serve();
    server.use(
      http.put('/api/platform-settings/:key', () =>
        HttpResponse.json({ code: 'conflict', message: 'changed' }, { status: 409 }),
      ),
    );
    show();
    const name = await card('Product name');
    const input = name.getByRole('textbox', { name: 'Name' });
    await userEvent.type(input, ' 2');
    await userEvent.click(name.getByRole('button', { name: 'Save name' }));
    expect(await name.findByRole('alert')).toHaveTextContent('Someone else changed this setting');
    expect(input).toHaveValue('Northwind Agents');
  });

  it('saves a largest size as automatic, and says what that is here', async () => {
    serve();
    show();
    const sizes = await card('Environment sizes');
    await userEvent.click(sizes.getByRole('checkbox', { name: 'Automatic largest memory' }));
    const memory = sizes.getByRole('textbox', { name: 'Largest memory' });
    expect(memory).toBeDisabled();
    await waitFor(() => expect(memory).toHaveAttribute('placeholder', '13Gi'));
    await userEvent.click(sizes.getByRole('button', { name: 'Save sizes' }));
    await waitFor(() => expect(writes).toHaveLength(1));
    expect(writes[0]!.body).toMatchObject({ value: { max: { cpu: '8', memory: '' } } });
  });

  it('offers and saves only what the release has', async () => {
    const stored = { ...CHANGED_SETTINGS.find((s) => s.key === 'disabled_software')! };
    stored.value = ['mongodb', 'dropped-since'];
    serve(view([...CHANGED_SETTINGS.filter((s) => s.key !== 'disabled_software'), stored]));
    const own = { ...MOCK_SOFTWARE.software[0]!, name: 'custom/search', label: 'search' };
    server.use(
      http.get('/api/environment-software', () =>
        HttpResponse.json({
          data: { ...MOCK_SOFTWARE, software: [...MOCK_SOFTWARE.software, own] },
        }),
      ),
    );
    show();
    const software = await card('Software');
    await userEvent.click(await software.findByRole('button', { name: /^Databases/ }));
    expect(software.queryByRole('checkbox', { name: 'search' })).toBeNull();
    await userEvent.click(software.getByRole('checkbox', { name: 'MySQL' }));
    await userEvent.click(software.getByRole('button', { name: 'Save software' }));
    await waitFor(() => expect(writes).toHaveLength(1));
    expect(writes[0]!.body).toMatchObject({ value: ['mongodb', 'mysql'] });
  });

  it('turns an entry off and accepts terms, each as its own setting', async () => {
    serve();
    show();
    const software = await card('Software');
    await userEvent.click(
      await software.findByRole('checkbox', { name: 'Accept the terms of SQL Server' }),
    );
    expect(software.getByRole('link', { name: 'Read them' })).toHaveAttribute(
      'href',
      'https://www.microsoft.com/licensing/terms',
    );
    await userEvent.click(software.getByRole('button', { name: /^Databases/ }));
    expect(software.getByRole('checkbox', { name: 'MongoDB' })).not.toBeChecked();
    await userEvent.click(software.getByRole('checkbox', { name: 'MySQL' }));
    await userEvent.click(software.getByRole('button', { name: 'Save software' }));
    await waitFor(() => expect(writes).toHaveLength(2));
    expect(writes).toEqual([
      { method: 'PUT', key: 'accepted_terms', body: { value: ['sqlserver'], version: 0 } },
      {
        method: 'PUT',
        key: 'disabled_software',
        body: { value: ['mongodb', 'mysql'], version: 1 },
      },
    ]);
  });
});

const ACCENT = '--hades-raw-accent-400';
/** A colour as a theme writes it. The lint rule for colours reads literals. */
const hex = (digits: string) => `#${digits}`;

describe('the theme editor', () => {
  // Below the two-column width the picture stands between the controls, so a sticky one would cover them.
  it.each([
    ['holds the picture in view beside the controls', true, 'sticky'],
    ['lets the picture scroll away where it stands between them', false, ''],
  ])('%s', async (_name, wide, position) => {
    const original = window.matchMedia;
    window.matchMedia = ((query: string) => ({
      matches: wide,
      media: query,
      addEventListener: () => {},
      removeEventListener: () => {},
    })) as unknown as typeof window.matchMedia;
    try {
      serve();
      show();
      const theme = await card('Theme');
      const heading = await theme.findByRole('heading', { name: 'Preview' });
      expect(heading.closest<HTMLElement>('[style*="grid-row"]')?.style.position).toBe(position);
    } finally {
      window.matchMedia = original;
    }
  });

  const theme = () => card('Theme');
  const bar = () => document.querySelector<HTMLElement>('[data-slot="save-bar"]')!;
  const savedTheme = () => readTheme((writes[0]!.body as { value: string }).value)!;
  const documentField = async (scope: Awaited<ReturnType<typeof theme>>) => {
    await userEvent.click(scope.getByRole('button', { name: 'Advanced' }));
    return scope.getByRole('textbox', { name: 'Theme document' });
  };
  const svg = (name = 'logo.svg') => new File(['<svg/>'], name, { type: 'image/svg+xml' });

  function answerUpload(answer: () => Response) {
    server.use(http.post('/api/platform-settings/theme-assets', answer));
  }

  it('goes from a palette to a saved theme, with what changed in words', async () => {
    serve(view(DEFAULT_SETTINGS));
    show();
    const scope = await theme();
    expect(bar()).toBeNull();
    const violet = scope.getByRole('button', { name: 'Violet' });
    await userEvent.click(violet);
    expect(violet).toHaveAttribute('aria-pressed', 'true');
    expect(bar()).toHaveTextContent('Changed: accent, greys');
    // The picture has the palette, and the page around it does not.
    const picture = scope.getByRole('img', { name: 'The console on dark' });
    const accent = paletteTokens('violet')[ACCENT]!.dark!;
    expect((picture.firstChild as HTMLElement).style.getPropertyValue(ACCENT)).toBe(accent);
    expect(document.documentElement.style.getPropertyValue(ACCENT)).toBe('');
    expect(document.querySelector('style[data-theme-preview]')).toBeNull();

    await userEvent.click(within(bar()).getByRole('button', { name: 'Save theme' }));
    await waitFor(() => expect(refresh).toHaveBeenCalled());
    expect(writes).toMatchObject([{ method: 'PUT', key: 'theme', body: { version: 0 } }]);
    expect(savedTheme().tokens).toEqual(paletteTokens('violet'));
    expect(scope.getByText(/theme=default/)).toBeInTheDocument();
    expect(bar()).toBeNull();
  });

  it('takes a pasted brand colour, and discards it', async () => {
    serve(view(DEFAULT_SETTINGS));
    show();
    const scope = await theme();
    const field = scope.getByRole('textbox', { name: 'Brand colour' });
    await userEvent.clear(field);
    await userEvent.click(field);
    await userEvent.paste('FFD400');
    expect(scope.getByText('On dark: as it is')).toBeInTheDocument();
    expect(scope.getByText('On light: darker, so that it reads')).toBeInTheDocument();
    expect(scope.getByText(/read well on dark and on light/)).toBeInTheDocument();
    await userEvent.tab();
    expect(field).toHaveValue(hex('ffd400'));

    await userEvent.click(within(bar()).getByRole('button', { name: 'Discard' }));
    expect(bar()).toBeNull();
    expect(scope.getByRole('button', { name: 'Default' })).toHaveAttribute('aria-pressed', 'true');
  });

  it('says what a colour is wrong with when the field is left', async () => {
    serve(view(DEFAULT_SETTINGS));
    show();
    const scope = await theme();
    const field = scope.getByRole('textbox', { name: 'Brand colour' });
    await userEvent.clear(field);
    await userEvent.type(field, 'teal');
    expect(scope.queryByText(/Write the colour as/)).not.toBeInTheDocument();
    await userEvent.tab();
    expect(scope.getByText('Write the colour as # and 6 digits.')).toBeInTheDocument();
    expect(bar()).toBeNull();
  });

  it('fixes a colour that is hard to read with one press', async () => {
    serve(view(withTheme(PALE_THEME)));
    show();
    const scope = await theme();
    expect(scope.getByText(/Links and accents are hard to read on light/)).toBeInTheDocument();
    await userEvent.click(scope.getByRole('button', { name: /^Use #/ }));
    expect(scope.queryByText(/hard to read/)).not.toBeInTheDocument();
    expect(bar()).toHaveTextContent('Changed: accent');
  });

  it('sets one colour of one mode by hand, and gives it back when it is emptied', async () => {
    serve(view(DEFAULT_SETTINGS));
    show();
    const scope = await theme();
    await userEvent.click(scope.getByRole('button', { name: 'Adjust each colour' }));
    const field = scope.getByRole('textbox', { name: 'Panels, light' });
    const before = (field as HTMLInputElement).value;
    await userEvent.clear(field);
    await userEvent.type(field, 'nope');
    await userEvent.tab();
    expect(scope.getByRole('alert')).toHaveTextContent('Write the colour as # and 6 digits.');
    await userEvent.clear(field);
    await userEvent.type(field, 'eeeeee');
    expect(bar()).toHaveTextContent('Changed: greys');
    expect(scope.getByRole('textbox', { name: 'Panels, dark' })).not.toHaveValue(hex('eeeeee'));
    await userEvent.clear(field);
    await userEvent.tab();
    expect(field).toHaveValue(before);
    expect(bar()).toBeNull();
  });

  it('stores a dropped logo and names its address for both modes', async () => {
    const url = 'https://console.test/theme-assets/a.svg';
    answerUpload(() =>
      HttpResponse.json({ data: { url, name: 'a.svg', size: 6 } }, { status: 201 }),
    );
    serve();
    show();
    const scope = await theme();
    const target = scope.getByRole('group', { name: 'Logo' });
    fireEvent.drop(within(target).getByText('On dark, the default'), {
      dataTransfer: { files: [svg()] },
    });
    await waitFor(() => expect(bar()).toHaveTextContent('Changed: logo'));
    expect(within(target).getByText('On light')).toBeInTheDocument();
    await userEvent.click(within(bar()).getByRole('button', { name: 'Save theme' }));
    await waitFor(() => expect(writes).toHaveLength(1));
    expect(savedTheme().logo).toEqual({ dark: url, light: url });
  });

  it('keeps what was changed while a file was on its way', async () => {
    const url = 'https://console.test/theme-assets/a.svg';
    let arrive = () => {};
    const arrived = new Promise<void>((resolve) => (arrive = resolve));
    server.use(
      http.post('/api/platform-settings/theme-assets', async () => {
        await arrived;
        return HttpResponse.json({ data: { url, name: 'a.svg', size: 6 } }, { status: 201 });
      }),
    );
    serve(view(DEFAULT_SETTINGS));
    show();
    const scope = await theme();
    await userEvent.upload(scope.getByLabelText('Logo, SVG file'), svg());
    await userEvent.click(scope.getByRole('button', { name: 'Violet' }));
    arrive();
    await waitFor(() => expect(bar()).toHaveTextContent('Changed: accent, greys, logo'));
  });

  it('shows the saved theme while the settings are read again', async () => {
    serve(view(DEFAULT_SETTINGS));
    show();
    const scope = await theme();
    server.use(http.get('/api/platform-settings', () => new Promise<never>(() => {})));
    const ember = scope.getByRole('button', { name: 'Ember' });
    await userEvent.click(ember);
    await userEvent.click(within(bar()).getByRole('button', { name: 'Save theme' }));
    await waitFor(() => expect(refresh).toHaveBeenCalled());
    expect(ember).toHaveAttribute('aria-pressed', 'true');
    expect(bar()).toBeNull();
  });

  it('goes back to the default when an emptied theme is saved', async () => {
    serve();
    show();
    const scope = await theme();
    fireEvent.change(await documentField(scope), { target: { value: '' } });
    await userEvent.click(within(bar()).getByRole('button', { name: 'Save theme' }));
    await waitFor(() => expect(writes).toHaveLength(1));
    expect(writes).toEqual([{ method: 'DELETE', key: 'theme', body: null }]);
    expect(await scope.findByRole('button', { name: 'Undo' })).toBeInTheDocument();
  });

  it('lets the controls wait while the document cannot be read', async () => {
    serve();
    show();
    const scope = await theme();
    const field = await documentField(scope);
    fireEvent.change(field, { target: { value: 'tokens: [' } });
    expect(await scope.findByText(/controls wait/)).toBeInTheDocument();
    expect(
      scope.getByRole('group', { name: 'Palettes', hidden: true }).closest('[inert]'),
    ).not.toBeNull();
    expect(field.closest('[inert]')).toBeNull();
  });

  it('shows one picture for each mode when the document names two', async () => {
    serve();
    show();
    const scope = await theme();
    const logo = within(scope.getByRole('group', { name: 'Logo' }));
    await userEvent.click(logo.getByRole('button', { name: 'One each' }));
    await userEvent.click(logo.getByRole('button', { name: 'One for both' }));
    fireEvent.change(await documentField(scope), {
      target: {
        value:
          'keelgateVersion: "1.0.0"\nslots:\n  logo:\n    dark: https://a.test/a.svg\n    light: https://a.test/b.svg\n',
      },
    });
    expect(logo.getByRole('button', { name: 'One each' })).toHaveAttribute('aria-pressed', 'true');
  });

  it('names the faults of a saved theme to a person who cannot change it', async () => {
    serve(view(CHANGED_SETTINGS, { theme_errors: [{ path: 'fonts', message: 'unknown key' }] }));
    show(['platform:settings:read']);
    const scope = await theme();
    expect(scope.getByText('unknown key')).toBeInTheDocument();
  });

  it('says why a file was refused, before and after it is sent', async () => {
    const sent = vi.fn();
    answerUpload(() => {
      sent();
      return HttpResponse.json(
        { code: 'invalid_field', message: 'invalid value: the SVG has the event attribute onload' },
        { status: 400 },
      );
    });
    serve();
    show();
    const scope = await theme();
    const input = scope.getByLabelText('Logo, SVG file');
    const user = userEvent.setup({ applyAccept: false });
    await user.upload(input, svg('logo.png'));
    expect(await scope.findByText(/This is no SVG/)).toBeInTheDocument();
    expect(sent).not.toHaveBeenCalled();
    await user.upload(input, svg());
    expect(await scope.findByText('The SVG has the event attribute onload')).toBeInTheDocument();
    expect(bar()).toBeNull();
  });

  it('names a fault beside its control and its line, and saves nothing', async () => {
    serve();
    show();
    const scope = await theme();
    const field = await documentField(scope);
    fireEvent.change(field, {
      target: {
        value: 'keelgateVersion: "1.0.0"\nslots:\n  logo:\n    dark: http://a.test/a.svg\n',
      },
    });
    expect(await scope.findByText(/^Line 4: .*is not an https/)).toBeInTheDocument();
    expect(within(scope.getByRole('group', { name: 'Logo' })).getByRole('alert')).toHaveTextContent(
      'is not an https',
    );
    expect(bar()).toHaveTextContent('1 fault to fix');
    expect(within(bar()).getByRole('button', { name: 'Save theme' })).toBeDisabled();
  });

  it('keeps comments and unknown entries when a control changes the document', async () => {
    const text = '# ours\nkeelgateVersion: "1.0.0"\ntokens:\n  --next: { dark: x }\n';
    serve(view(withTheme(text)));
    show();
    const scope = await theme();
    const field = await documentField(scope);
    await userEvent.click(scope.getByRole('button', { name: 'Cool' }));
    expect((field as HTMLTextAreaElement).value).toContain('# ours');
    expect((field as HTMLTextAreaElement).value).toContain('--next: { dark: x }');
    expect(await scope.findByText(/does not know and leaves out: --next/)).toBeInTheDocument();
    await userEvent.click(scope.getByRole('button', { name: 'Neutral' }));
    expect(field).toHaveValue(text);
  });

  it('draws the whole console with it only when asked, until Escape', async () => {
    serve();
    show();
    const scope = await theme();
    await userEvent.click(scope.getByRole('button', { name: 'Ember' }));
    const button = scope.getByRole('button', { name: 'Try it on the whole console' });
    await waitFor(() => expect(button).toBeEnabled());
    await userEvent.click(button);
    const preview = () => document.querySelector('style[data-theme-preview]');
    await waitFor(() => expect(preview()).toHaveTextContent(paletteTokens('ember')[ACCENT]!.dark!));
    await userEvent.keyboard('{Escape}');
    expect(preview()).toBeNull();
    expect(bar()).toHaveTextContent('Changed');
  });

  it('restores the default after asking, and takes it back', async () => {
    let settings = CHANGED_SETTINGS;
    serve();
    server.use(
      http.get('/api/platform-settings', () => HttpResponse.json({ data: view(settings) })),
    );
    show();
    const scope = await theme();
    await userEvent.click(scope.getByRole('button', { name: 'Restore default theme' }));
    const dialog = await screen.findByRole('dialog');
    expect(writes).toEqual([]);
    settings = CHANGED_SETTINGS.map((s) =>
      s.key === 'theme' ? { ...s, value: null, source: 'default' as const, version: 2 } : s,
    );
    await userEvent.click(within(dialog).getByRole('button', { name: 'Restore default' }));
    const undo = await scope.findByRole('button', { name: 'Undo' });
    await waitFor(() => expect(undo).toBeEnabled());
    await userEvent.click(undo);
    await waitFor(() => expect(writes).toHaveLength(2));
    expect(writes).toEqual([
      { method: 'DELETE', key: 'theme', body: null },
      { method: 'PUT', key: 'theme', body: { value: THEME_DOCUMENT, version: 2 } },
    ]);
  });

  it('says why the default was not restored', async () => {
    serve();
    server.use(
      http.delete('/api/platform-settings/:key', () =>
        HttpResponse.json({ code: 'internal', message: 'the database is away' }, { status: 500 }),
      ),
    );
    show();
    const scope = await theme();
    await userEvent.click(scope.getByRole('button', { name: 'Restore default theme' }));
    const dialog = await screen.findByRole('dialog');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Restore default' }));
    expect(await within(dialog).findByText('The database is away')).toBeInTheDocument();
  });

  it('asks for the name in one place', async () => {
    serve();
    show();
    const scope = await theme();
    expect(scope.queryByRole('textbox', { name: 'Name in the theme' })).not.toBeInTheDocument();
    await documentField(scope);
    expect(scope.getByText(/The product name set above is shown/)).toBeInTheDocument();
  });

  it.each([
    ['without the scope', ['platform:settings:read'], view(CHANGED_SETTINGS)],
    ['with a mounted file', SCOPES, view(DEFAULT_SETTINGS, { theme_file: true })],
  ])('shows the values and the picture %s, and no control', async (_, scopes, data) => {
    serve(data);
    renderWithProviders(<PlatformSettingsPage themeInUse={readTheme(THEME_DOCUMENT)} />, {
      scopes,
    });
    const scope = await theme();
    expect(scope.getByText(`${hex('3fb8a0')} on dark`)).toBeInTheDocument();
    expect(scope.getByRole('img', { name: 'The sign-in page on light' })).toBeInTheDocument();
    expect(scope.queryByRole('textbox')).not.toBeInTheDocument();
    expect(scope.queryByRole('button')).not.toBeInTheDocument();
  });

  it('shows the theme in use to an organization that does not manage the platform', async () => {
    server.use(
      http.get('/api/platform-settings', () =>
        HttpResponse.json({ code: 'not_platform_tenant', message: 'no' }, { status: 403 }),
      ),
    );
    renderWithProviders(<PlatformSettingsPage themeInUse={readTheme(THEME_DOCUMENT)} />, {
      scopes: SCOPES,
    });
    const scope = await card('Theme in use');
    expect(scope.getByText(`${hex('0b7a66')} on light`)).toBeInTheDocument();
  });
});
