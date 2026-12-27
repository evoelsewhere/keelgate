/** Integration tests for the search of the console: opening it, what it finds, and going there. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { JumpToButton, JumpToProvider } from './jump-to';
import { openRun } from './shell-test-support';

const nav = vi.hoisted(() => ({ push: vi.fn() }));
vi.mock('next/navigation', () => ({
  usePathname: () => '/runs',
  useSearchParams: () => new URLSearchParams(),
  useRouter: () => ({ push: nav.push }),
}));

const asked: string[] = [];
beforeEach(() => {
  // The list measures itself, which jsdom cannot.
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      disconnect() {}
      unobserve() {}
    },
  );
  Element.prototype.scrollIntoView = () => {};
  nav.push.mockClear();
  asked.length = 0;
  server.use(
    http.get('/api/agents/types', () => {
      asked.push('agents');
      return HttpResponse.json({
        data: [
          { id: 'at-1', name: 'Builder', slug: 'builder' },
          { id: 'at-2', name: 'Scoper', slug: 'scoper' },
        ],
      });
    }),
    http.get('/api/agents/runs', () =>
      HttpResponse.json({ data: [openRun('r-1', 'active')], next_cursor: null }),
    ),
    http.get('/api/triggers', () => {
      asked.push('triggers');
      return HttpResponse.json({
        data: { triggers: [{ id: 't-1', name: 'factory-build', enabled: false }], stats: null },
      });
    }),
  );
});
afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

const ALL = ['agents:read', 'agents:write', 'triggers:read', 'platform:read'];

async function open(scopes = ALL) {
  const user = userEvent.setup();
  renderWithProviders(
    <JumpToProvider>
      <JumpToButton form="field" />
    </JumpToProvider>,
    { scopes },
  );
  await user.click(screen.getByRole('button', { name: /Jump to/ }));
  return { user, field: await screen.findByRole('combobox') };
}
const options = () => screen.getAllByRole('option').map((o) => o.textContent);

describe('opening', () => {
  const renderClosed = () =>
    renderWithProviders(
      <JumpToProvider>
        <JumpToButton form="icon" />
      </JumpToProvider>,
      { scopes: ALL },
    );

  it.each([
    ['MacIntel', { metaKey: true }, { ctrlKey: true }],
    ['Win32', { ctrlKey: true }, { altKey: true }],
  ])('opens and closes with its key on %s', async (platform, right, wrong) => {
    vi.spyOn(navigator, 'platform', 'get').mockReturnValue(platform);
    renderClosed();
    fireEvent.keyDown(document, { key: 'k', ...wrong });
    expect(screen.queryByRole('dialog')).toBeNull();
    fireEvent.keyDown(document, { key: 'k', ...right });
    expect(await screen.findByRole('dialog', { name: 'Jump to' })).toBeVisible();
    fireEvent.keyDown(document, { key: 'k', ...right });
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  });

  it('starts in the field, and Escape gives the focus back', async () => {
    const { user, field } = await open();
    expect(field).toHaveFocus();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.getByRole('button', { name: /Jump to/ })).toHaveFocus());
  });
});

describe('what it finds', () => {
  it('starts with recent runs, the pages and the action', async () => {
    await open();
    await screen.findByRole('option', { name: /Task r-1/ });
    const [first, second] = options();
    expect(first).toContain('Task r-1');
    expect(second).toBe('Dashboard');
    expect(options()).toContain('DeliveriesFactories');
    expect(options().at(-1)).toBe('New agent');
  });

  it('goes with Enter to the agent that was typed', async () => {
    const { user, field } = await open();
    await user.type(field, 'build');
    await screen.findByRole('option', { name: 'Builder' });
    expect(options()).toEqual([
      'Builder',
      'Task r-1Builder, running',
      'factory-buildOff',
      'Search all runs for "build"',
    ]);
    await user.keyboard('{Enter}');
    expect(nav.push).toHaveBeenCalledWith('/agents/builder');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  });

  it('finds a page by its place and its name, in any order', async () => {
    const { user, field } = await open();
    await user.type(field, 'grants policy');
    await user.click(await screen.findByRole('option', { name: /Grants/ }));
    expect(nav.push).toHaveBeenCalledWith('/policy/grants');
  });

  it.each([
    ['agents', 'All agentsFactories', '/agents'],
    ['triggers', 'All triggersFactories', '/triggers'],
  ])('finds the list of all %s by that word', async (word, name, href) => {
    const { user, field } = await open();
    await user.type(field, word);
    await waitFor(() => expect(options()).toContain(name));
    await user.click(screen.getAllByRole('option').find((o) => o.textContent === name)!);
    expect(nav.push).toHaveBeenCalledWith(href);
  });

  it('finds a place by its former name, and a page that the top bar leaves out', async () => {
    const { user, field } = await open(['skills:read']);
    await user.type(field, 'catalogs');
    await waitFor(() =>
      expect(options().slice(0, 3)).toEqual([
        'LibrarySkills & plugins',
        'BundlesSkills & plugins',
        'SourcesSkills & plugins',
      ]),
    );
    await user.click(screen.getByRole('option', { name: /Sources/ }));
    expect(nav.push).toHaveBeenCalledWith('/catalogs/sources');
  });

  it('passes what it does not find on to the Runs page', async () => {
    const { user, field } = await open();
    await user.type(field, 'zebra 7');
    await waitFor(() => expect(options()).toEqual(['Search all runs for "zebra 7"']));
    await user.click(screen.getByRole('option'));
    expect(nav.push).toHaveBeenCalledWith('/runs?q=zebra+7');
  });

  it('neither offers nor asks for what the viewer may not open', async () => {
    await open(['events:read']);
    await screen.findByRole('option', { name: /Task r-1/ });
    expect(options()).not.toContain('New agent');
    expect(options()).not.toContain('All agentsFactories');
    expect(options()).toContain('Events');
    expect(asked).toEqual([]);
  });
});
