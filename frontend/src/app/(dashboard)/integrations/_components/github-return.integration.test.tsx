/** Integration tests for the two pages GitHub returns to, with the BFF served by MSW. */
import { StrictMode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { GithubCreated } from './github-created';
import { GithubInstalled } from './github-installed';
import { CONNECTING_GITHUB, CONSOLE_GITHUB, SETUPS } from './integrations-mock-data';

const nav = vi.hoisted(() => ({ replace: vi.fn(), query: '' }));
vi.mock('next/navigation', () => ({
  useRouter: () => ({ replace: nav.replace, push: vi.fn() }),
  useSearchParams: () => new URLSearchParams(nav.query),
}));

const leave = vi.hoisted(() => vi.fn(() => true));
vi.mock('../_utils/leave', () => ({ leaveTo: leave, postManifest: vi.fn() }));

const INSTALL_URL = 'https://github.com/apps/keelgate-acme/installations/new';
const SETUP = SETUPS[0]!;

beforeEach(() => {
  nav.replace.mockReset();
  leave.mockClear();
});
afterEach(() => window.history.replaceState(null, '', '/'));

describe('the return after GitHub made the app', () => {
  let exchanged: unknown[];

  beforeEach(() => {
    exchanged = [];
    nav.query = 'code=code-1&state=state-1';
    window.history.replaceState(null, '', `/integrations/github/created?${nav.query}`);
    server.use(
      http.post('/api/integrations/github/setups/exchange', async ({ request }) => {
        exchanged.push(await request.json());
        return HttpResponse.json({
          data: { id: 'setup-1', name: 'github', install_url: INSTALL_URL },
        });
      }),
    );
  });

  it('sends code and state once, removes them and goes to install the app', async () => {
    renderWithProviders(
      <StrictMode>
        <GithubCreated />
      </StrictMode>,
    );

    await waitFor(() => expect(leave).toHaveBeenCalledWith(INSTALL_URL));
    expect(exchanged).toEqual([{ code: 'code-1', state: 'state-1' }]);
    expect(window.location.search).toBe('');
    expect(document.body.innerHTML).not.toContain('code-1');
  });

  it('says what happened and offers to start again', async () => {
    server.use(
      http.post('/api/integrations/github/setups/exchange', () =>
        HttpResponse.json(
          {
            code: 'resource_not_found',
            message: 'this setup is unknown, expired or already used; start again',
          },
          { status: 404 },
        ),
      ),
    );
    renderWithProviders(<GithubCreated />);

    expect(
      await screen.findByText(
        /^This setup is unknown, expired or already used; start again\. If GitHub already created/,
      ),
    ).toBeVisible();
    expect(leave).not.toHaveBeenCalled();
    expect(screen.getByRole('link', { name: 'Back to Integrations' })).toHaveAttribute(
      'href',
      '/integrations',
    );
    await userEvent.click(screen.getByRole('button', { name: 'Start again' }));
    expect(screen.getByRole('dialog')).toHaveTextContent('Connect GitHub');
  });

  it('sends nothing from an address without them', async () => {
    nav.query = '';
    renderWithProviders(<GithubCreated />);

    expect(await screen.findByText(/nothing to finish/)).toBeVisible();
    expect(exchanged).toEqual([]);
  });
});

describe('the return after the app was installed', () => {
  let finishes: number;

  function serveFinish(...answers: (object | number)[]) {
    server.use(
      http.post('/api/integrations/github/setups/:id/finish', () => {
        const answer = answers[Math.min(finishes, answers.length - 1)]!;
        finishes += 1;
        return typeof answer === 'number'
          ? HttpResponse.json(
              { code: 'error', message: 'The app is suspended.' },
              { status: answer },
            )
          : HttpResponse.json({ data: answer });
      }),
      http.get('/api/integrations/setups', () => HttpResponse.json({ data: { setups: SETUPS } })),
    );
  }
  const connected = (integration = CONSOLE_GITHUB.integration) => ({
    status: 'connected',
    integration,
  });
  const open = () =>
    renderWithProviders(
      <StrictMode>
        <GithubInstalled id={SETUP.id} />
      </StrictMode>,
    );

  beforeEach(() => {
    finishes = 0;
  });

  it('finishes once and opens a connected integration', async () => {
    serveFinish(connected());
    open();

    await waitFor(() =>
      expect(nav.replace).toHaveBeenCalledWith('/integrations/github-example-org'),
    );
    expect(finishes).toBe(1);
  });

  it('waits for a connecting one, then opens it', { timeout: 10_000 }, async () => {
    serveFinish(connected(CONNECTING_GITHUB.integration));
    server.use(
      http.get('/api/integrations/:name', () =>
        HttpResponse.json({
          data: { ...CONNECTING_GITHUB.integration, state: 'connected' },
        }),
      ),
    );
    open();

    expect(await screen.findByText('Connecting GitHub')).toBeVisible();
    await waitFor(() => expect(nav.replace).toHaveBeenCalledWith('/integrations/github'), {
      timeout: 5_000,
    });
  });

  it('explains a wait for approval, links to GitHub and checks again', async () => {
    serveFinish({ status: 'waiting' }, connected());
    open();

    expect(await screen.findByText('Waiting for the installation')).toBeVisible();
    expect(screen.getByRole('link', { name: 'Install on GitHub' })).toHaveAttribute(
      'href',
      SETUP.install_url,
    );
    await userEvent.click(screen.getByRole('button', { name: 'Check again' }));
    await waitFor(() => expect(nav.replace).toHaveBeenCalled());
  });

  it('shows a refusal and can try again', async () => {
    serveFinish(409, connected());
    open();

    expect(await screen.findByText('The app is suspended.')).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: 'Check again' }));
    await waitFor(() => expect(nav.replace).toHaveBeenCalled());
  });

  it('says a setup that is gone is not open any more', async () => {
    serveFinish(404);
    open();

    expect(await screen.findByText('This setup is not open any more')).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Check again' })).not.toBeInTheDocument();
  });
});
