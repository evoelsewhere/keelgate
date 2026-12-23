/** Integration tests for one integration's page, with the BFF served by MSW. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { IntegrationDetailPage } from './integration-detail-page';
import { GITHUB, SLACK, SLACK_NEEDS_SETUP, membersPage } from './integrations-mock-data';
import type { MockIntegration } from './integrations-mock-data';

vi.mock('next/navigation', () => ({ useRouter: () => ({ push: vi.fn() }) }));

const refused = () =>
  HttpResponse.json({ code: 'forbidden', message: 'forbidden' }, { status: 403 });

/** Serves one integration and its members, and records each members query. */
function serveDetail(mock: MockIntegration) {
  const queries: string[] = [];
  server.use(
    http.get('/api/integrations/:name', () => HttpResponse.json({ data: mock.integration })),
    http.get('/api/integrations/:name/members', ({ request }) => {
      const { searchParams } = new URL(request.url);
      queries.push(searchParams.toString());
      return HttpResponse.json({ data: membersPage(mock, searchParams) });
    }),
  );
  return queries;
}

/** jsdom has no layout, so the test says whether the table fits. */
function setViewport(wide: boolean) {
  vi.spyOn(window, 'matchMedia').mockImplementation(
    (query) =>
      ({
        matches: wide,
        media: query,
        onchange: null,
        addEventListener: () => {},
        removeEventListener: () => {},
        addListener: () => {},
        removeListener: () => {},
        dispatchEvent: () => false,
      }) as MediaQueryList,
  );
}

const open = (name = 'github-example-org') =>
  renderWithProviders(<IntegrationDetailPage name={name} />);

beforeEach(() => setViewport(true));
afterEach(() => vi.restoreAllMocks());

describe('IntegrationDetailPage', () => {
  it('leads with the account, its state and what uses it, each a link', async () => {
    serveDetail(GITHUB);
    open();

    expect(await screen.findByRole('heading', { name: 'example-org' })).toBeVisible();
    expect(screen.getByText('Working')).toBeVisible();
    expect(screen.getByRole('link', { name: '5 triggers' })).toHaveAttribute(
      'href',
      '/triggers?source=github-example-org',
    );
    expect(screen.getByRole('link', { name: '5 agents' })).toHaveAttribute('href', '/agents');
    expect(screen.getByRole('link', { name: 'Connection github-example-org' })).toHaveAttribute(
      'href',
      '/integrations?connection=github-example-org&tab=connections',
    );
    expect(screen.getByRole('link', { name: 'MCP server github-example-org' })).toHaveAttribute(
      'href',
      '/mcp-gateway/github-example-org',
    );
    expect(await screen.findByText('8 of 12 linked')).toBeVisible();
    expect(screen.getByText('dana-lee')).toBeVisible();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('says first what stops working and which secret to add', async () => {
    serveDetail(SLACK_NEEDS_SETUP);
    open('slack-support');

    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('Slack triggers cannot start agents yet');
    expect(alert).toHaveTextContent('The secret slack-support has no key signingSecret.');
    expect(screen.getByText('Needs setup')).toBeVisible();
  });

  it('searches and filters people on the server, one request per change', async () => {
    const queries = serveDetail(GITHUB);
    open();
    await screen.findByText('8 of 12 linked');
    expect(queries).toEqual(['page=1']);

    await userEvent.type(screen.getByPlaceholderText('Search people…'), 'dana');
    await waitFor(() => expect(queries).toEqual(['page=1', 'page=1&search=dana']));
    await waitFor(() => expect(screen.queryByText('Dev Operator')).not.toBeInTheDocument());
    // The counts are the tenant's, whatever the search.
    expect(screen.getByText('8 of 12 linked')).toBeVisible();

    await userEvent.clear(screen.getByPlaceholderText('Search people…'));
    const filter = screen.getByRole('group', { name: 'Filter by link state' });
    await userEvent.click(within(filter).getByRole('button', { name: 'Not linked' }));
    await waitFor(() => expect(queries.at(-1)).toBe('page=1&state=not_linked'));
  });

  it('marks a person matched by email', async () => {
    serveDetail(SLACK);
    open('slack-engineering');

    expect((await screen.findAllByText(/ by email$/)).length).toBeGreaterThan(0);
  });

  it('shows no people and reads no members with account linking off', async () => {
    const integration = {
      ...GITHUB.integration,
      account_linking: { enabled: false, email_matching: false },
    };
    const queries = serveDetail({ ...GITHUB, integration });
    open();

    expect(await screen.findByRole('heading', { name: 'example-org' })).toBeVisible();
    expect(screen.queryByText('People')).not.toBeInTheDocument();
    expect(queries).toEqual([]);
  });

  it('keeps the header and says one line to a reader who cannot see the people', async () => {
    serveDetail(GITHUB);
    server.use(http.get('/api/integrations/:name/members', refused));
    open();

    expect(
      await screen.findByText('You cannot see who is linked. Ask an admin for access.'),
    ).toBeVisible();
    expect(screen.getByRole('heading', { name: 'example-org' })).toBeVisible();
    expect(screen.queryByPlaceholderText('Search people…')).not.toBeInTheDocument();
  });

  it('lists the people as rows on a narrow screen, searched and filtered on the server', async () => {
    setViewport(false);
    const queries = serveDetail(GITHUB);
    open();
    await screen.findByText('8 of 12 linked');
    expect(screen.queryByRole('table')).not.toBeInTheDocument();

    await userEvent.type(screen.getByPlaceholderText('Search people…'), 'dana');
    await waitFor(() => expect(queries).toEqual(['page=1', 'page=1&search=dana']));
    await userEvent.clear(screen.getByPlaceholderText('Search people…'));
    await userEvent.click(screen.getByRole('button', { name: 'Not linked' }));
    await waitFor(() => expect(queries.at(-1)).toBe('page=1&state=not_linked'));
  });

  it('says an unknown integration is not found', async () => {
    server.use(
      http.get('/api/integrations/:name', () =>
        HttpResponse.json({ code: 'not_found', message: 'not found' }, { status: 404 }),
      ),
    );
    open('missing');

    expect(await screen.findByText('Integration not found')).toBeVisible();
  });

  it('says it did not load, and reads it again on Try again', async () => {
    server.use(http.get('/api/integrations/:name', () => HttpResponse.json({}, { status: 503 })));
    open();
    expect(await screen.findByText('This integration did not load')).toBeVisible();

    serveDetail(GITHUB);
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByRole('heading', { name: 'example-org' })).toBeVisible();
  });
});
