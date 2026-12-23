/** Integration tests for adding, changing and deleting Marketplaces on the Skills page. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { ALL_TEST_SCOPES, renderWithProviders } from '@keelgate/test-utils';
import type { Marketplace } from '@keelgate/shared/api';
import { MARKETPLACES_WRITE_SCOPE, browseQuery } from '../_types';
import { SkillsShell } from './skills-shell';
import { MARKETPLACE_FIXTURES, storyOverview } from './skills-story-fixtures';

const refresh = vi.fn();
vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: vi.fn(), refresh }),
  useSearchParams: () => new URLSearchParams(window.location.search),
}));

const SCOPES = [...ALL_TEST_SCOPES, MARKETPLACES_WRITE_SCOPE];
const CONSOLE: Marketplace = {
  ...MARKETPLACE_FIXTURES[0],
  slug: 'team-skills',
  repository: 'example-org/team-skills',
  source: 'api',
  integration: 'github-main',
};
const INTEGRATIONS = [
  { name: 'github-main', provider: 'github', connection: 'github-main', display_name: '' },
  { name: 'slack-main', provider: 'slack', connection: '', display_name: '' },
];

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });

/** Answers the integrations list, the skills page and, through `write`, every Marketplace write. */
function stubFetch(
  write: (url: string, init: RequestInit) => Response,
  integrations = INTEGRATIONS,
) {
  const mock = vi.fn(async (input: RequestInfo | URL, init: RequestInit = {}) => {
    const url = String(input);
    if (url.includes('/api/integrations')) return json({ data: { integrations } });
    if (url.includes('/api/skills/marketplaces')) return write(url, init);
    return json({ data: { skills: [], total: 0, offset: 0, limit: 10 } });
  });
  vi.stubGlobal('fetch', mock);
  return mock;
}

const writes = (mock: ReturnType<typeof stubFetch>) =>
  mock.mock.calls
    .filter(([url]) => String(url).includes('/api/skills/marketplaces'))
    .map(([url, init]) => [
      init?.method,
      String(url),
      init?.body ? JSON.parse(String(init.body)) : undefined,
    ]);

function renderPage(
  marketplaces: Marketplace[],
  { scopes = SCOPES, apiAuthoring = true, tab = '' } = {},
) {
  const overview = { ...storyOverview(), marketplaces };
  window.history.replaceState(null, '', `/skills${tab || browseQuery(overview.browse)}`);
  return renderWithProviders(
    <SkillsShell
      initialOverview={overview}
      initialError={null}
      initialBundles={[]}
      initialBundlesError={null}
    />,
    { scopes, apiAuthoring },
  );
}

const addButton = () => screen.queryByRole('button', { name: 'Add marketplace' });

beforeEach(() => {
  refresh.mockReset();
  vi.unstubAllGlobals();
});

describe('Add marketplace', () => {
  it('is offered in the empty state only with the scope and API authoring', () => {
    const without = renderPage([], {
      scopes: ALL_TEST_SCOPES.filter((s) => s !== MARKETPLACES_WRITE_SCOPE),
    });
    expect(addButton()).not.toBeInTheDocument();
    without.unmount();

    const locked = renderPage([], { apiAuthoring: false });
    expect(addButton()).not.toBeInTheDocument();
    locked.unmount();

    renderPage([]);
    expect(addButton()).toBeVisible();
  });

  it('sends the form and reloads the Marketplaces', async () => {
    const mock = stubFetch(() => json({ data: CONSOLE }, 201));
    renderPage([]);

    await userEvent.click(addButton()!);
    await userEvent.type(screen.getByLabelText(/^Slug/), 'Team Skills');
    await userEvent.type(screen.getByLabelText(/^GitHub owner/), 'example-org');
    await userEvent.type(screen.getByLabelText(/^Repository/), 'team-skills');
    // The tenant's only GitHub integration is chosen already.
    await waitFor(() =>
      expect(screen.getByLabelText(/^GitHub integration/)).toHaveValue('github-main'),
    );
    expect(screen.queryByRole('option', { name: 'slack-main' })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Add marketplace' }));

    await waitFor(() => expect(refresh).toHaveBeenCalled());
    expect(writes(mock)).toEqual([
      [
        'POST',
        '/api/skills/marketplaces',
        {
          slug: 'team-skills',
          origin: 'internal',
          owner: 'example-org',
          repo: 'team-skills',
          ref: '',
          integration: 'github-main',
        },
      ],
    ]);
  });

  it('shows the refusal in the form and keeps it open', async () => {
    const message =
      "The repository or ref was not found, or the integration's GitHub App cannot read it.";
    stubFetch(() => json({ code: 'repository_unreadable', message }, 400));
    renderPage([]);

    await userEvent.click(addButton()!);
    await userEvent.type(screen.getByLabelText(/^Slug/), 'team');
    await userEvent.type(screen.getByLabelText(/^GitHub owner/), 'example-org');
    await userEvent.type(screen.getByLabelText(/^Repository/), 'missing');
    await screen.findByRole('option', { name: 'github-main' });
    await userEvent.click(screen.getByRole('button', { name: 'Add marketplace' }));

    expect(await screen.findByText(message)).toBeVisible();
    expect(screen.getByLabelText(/^Repository/)).toHaveValue('missing');
    expect(refresh).not.toHaveBeenCalled();
  });

  it('says when the tenant has no GitHub integration', async () => {
    stubFetch(() => json({}), []);
    renderPage([]);

    await userEvent.click(addButton()!);

    expect(await screen.findByText(/This tenant has no GitHub integration/)).toBeVisible();
  });
});

describe('Marketplaces tab', () => {
  const tab = '?tab=marketplaces';

  it('offers Edit and Delete only for a console Marketplace', () => {
    renderPage([MARKETPLACE_FIXTURES[0], CONSOLE], { tab });

    expect(screen.getByText('Managed in git')).toBeVisible();
    expect(screen.getByRole('button', { name: 'Edit team-skills' })).toBeVisible();
    expect(screen.getByRole('button', { name: 'Delete team-skills' })).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Edit anthropic-skills' })).not.toBeInTheDocument();
  });

  it('shows the conflict of a shadowed one and leaves it out of the Catalog', async () => {
    const conflict = 'A marketplace managed in git has the same slug or repository.';
    renderPage([MARKETPLACE_FIXTURES[0], { ...CONSOLE, slug: 'anthropic-skills', conflict }], {
      tab,
    });
    expect(screen.getByText(conflict)).toBeVisible();

    await userEvent.click(screen.getByRole('tab', { name: 'Catalog' }));

    expect(
      screen.queryByRole('button', { name: /^example-org\/team-skills/ }),
    ).not.toBeInTheDocument();
  });

  it('names the declared repository on a card when a console one has its slug', () => {
    const declared = MARKETPLACE_FIXTURES[0];
    renderPage([
      declared,
      { ...CONSOLE, slug: declared.slug, conflict: 'A marketplace managed in git has this slug.' },
    ]);

    expect(screen.queryByText(CONSOLE.repository)).not.toBeInTheDocument();
    // The chip and at least one card.
    expect(screen.getAllByText(declared.repository).length).toBeGreaterThan(1);
  });

  it('sends only the changed fields', async () => {
    const mock = stubFetch(() => json({ data: CONSOLE }));
    renderPage([CONSOLE], { tab });

    await userEvent.click(screen.getByRole('button', { name: 'Edit team-skills' }));
    expect(screen.getByLabelText(/^Slug/)).toBeDisabled();
    await userEvent.clear(screen.getByLabelText(/^Ref/));
    await userEvent.type(screen.getByLabelText(/^Ref/), 'release');
    await screen.findByRole('option', { name: 'github-main' });
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));

    await waitFor(() => expect(refresh).toHaveBeenCalled());
    expect(writes(mock)).toEqual([
      ['PATCH', '/api/skills/marketplaces/team-skills', { ref: 'release' }],
    ]);
  });

  it('names the bundles that use a Marketplace before it deletes it', async () => {
    const mock = stubFetch((url) =>
      url.includes('confirm=true')
        ? new Response(null, { status: 204 })
        : json(
            {
              code: 'marketplace_in_use',
              message: 'Bundles use it.',
              details: { bundles: [{ slug: 'review', name: 'Code review kit' }] },
            },
            409,
          ),
    );
    renderPage([CONSOLE], { tab });

    await userEvent.click(screen.getByRole('button', { name: 'Delete team-skills' }));
    await userEvent.click(screen.getByRole('button', { name: 'Delete' }));
    expect(await screen.findByText('Code review kit')).toBeVisible();
    expect(refresh).not.toHaveBeenCalled();

    await userEvent.click(screen.getByRole('button', { name: 'Delete anyway' }));

    await waitFor(() => expect(refresh).toHaveBeenCalled());
    expect(writes(mock).map(([method, url]) => [method, url])).toEqual([
      ['DELETE', '/api/skills/marketplaces/team-skills'],
      ['DELETE', '/api/skills/marketplaces/team-skills?confirm=true'],
    ]);
  });
});
