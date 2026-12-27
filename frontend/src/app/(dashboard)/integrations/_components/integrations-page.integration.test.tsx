/** Integration tests for the Integrations list, with the BFF served by MSW. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { recordCard } from '@keelgate/test-utils/record-card';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { IntegrationsPage } from './integrations-page';
import { DEFAULT_INTEGRATIONS, GITHUB, SLACK, listOf } from './integrations-mock-data';

const push = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ push }) }));

const refused = () =>
  HttpResponse.json({ code: 'forbidden', message: 'forbidden' }, { status: 403 });

/** `matchMedia` answers `(min-width: 768px)` with `desktop`; jsdom has no layout, so the test picks the width. */
function setViewport(desktop: boolean) {
  vi.spyOn(window, 'matchMedia').mockImplementation(
    (query) =>
      ({
        matches: desktop,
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

// The tables are the desktop layout; the narrow tests below choose their own width.
beforeEach(() => {
  push.mockReset();
  setViewport(true);
});
afterEach(() => vi.restoreAllMocks());

describe('IntegrationsPage', () => {
  const serve = (rows = DEFAULT_INTEGRATIONS, people = true) =>
    server.use(
      http.get('/api/integrations', () => HttpResponse.json({ data: listOf(rows, people) })),
      http.get('/api/integrations/setups', () => HttpResponse.json({ data: { setups: [] } })),
    );

  it('lists problems first, with the state and the reason in words', async () => {
    serve();
    renderWithProviders(<IntegrationsPage />);

    expect(await screen.findByText('example-org')).toBeVisible();
    const first = screen.getAllByRole('row')[1]!;
    expect(first).toHaveTextContent('Needs setup');
    expect(first).toHaveTextContent('Trigger source has no signing secret');
    expect(first).toHaveTextContent('Slack workspace');
    expect(screen.getAllByText('Working')).toHaveLength(2);
    expect(screen.getByText('8 of 12')).toBeVisible();

    await userEvent.click(screen.getByLabelText('Open github-example-org'));
    expect(push).toHaveBeenCalledWith('/integrations/github-example-org');
  });

  it('narrows to what needs attention from the filter', async () => {
    serve();
    renderWithProviders(<IntegrationsPage />);

    await userEvent.click(await screen.findByRole('button', { name: /^Needs attention/ }));
    expect(screen.getAllByRole('row')).toHaveLength(2);
  });

  it('offers no filter while everything works, and search only from six on', async () => {
    serve([GITHUB, SLACK]);
    renderWithProviders(<IntegrationsPage />);

    expect(await screen.findByText('example-org')).toBeVisible();
    expect(screen.queryByRole('group', { name: /Filter integrations/ })).not.toBeInTheDocument();
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
  });

  it('lists a row each on a narrow screen, with what uses it in one line', async () => {
    setViewport(false);
    serve();
    renderWithProviders(<IntegrationsPage />);

    expect(await screen.findByText('example-org')).toBeVisible();
    expect(screen.queryByRole('table')).not.toBeInTheDocument();
    const first = recordCard(/^Open /);
    expect(first).toHaveTextContent('Needs setup');
    expect(first).toHaveTextContent('Trigger source has no signing secret');
    expect(screen.getByText('5 triggers, 5 agents, 8 of 12 people linked')).toBeVisible();

    await userEvent.click(screen.getByLabelText('Open github-example-org'));
    expect(push).toHaveBeenCalledWith('/integrations/github-example-org');
  });

  it('leaves out the people column for a reader who cannot see the tenant people', async () => {
    serve(DEFAULT_INTEGRATIONS, false);
    renderWithProviders(<IntegrationsPage />);

    expect(await screen.findByText('example-org')).toBeVisible();
    expect(screen.queryByText('People linked')).not.toBeInTheDocument();
  });

  it('says so when there are no integrations', async () => {
    serve([]);
    renderWithProviders(<IntegrationsPage />);

    expect(await screen.findByText('No integrations yet')).toBeVisible();
  });

  it('says the list did not load, and reads it again on Try again', async () => {
    server.use(http.get('/api/integrations', refused));
    renderWithProviders(<IntegrationsPage />);

    expect(await screen.findByText('Integrations did not load')).toBeVisible();
    expect(screen.getByText('You do not have access to integrations.')).toBeVisible();
    serve();
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByText('example-org')).toBeVisible();
  });
});
