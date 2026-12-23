/**
 * Integration tests for the page of a console integration of a provider with a form: the first
 * event, the warnings and its credentials, with the BFF served by MSW.
 */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import type { WebhookSource } from '@keelgate/shared/api';
import { IntegrationDetailPage } from './integration-detail-page';
import {
  CONSOLE_SLACK,
  NO_EVENTS,
  WARNED_GITLAB,
  membersPage,
  sourceOf,
  type MockIntegration,
} from './integrations-mock-data';

vi.mock('next/navigation', () => ({ useRouter: () => ({ push: vi.fn() }) }));
vi.mock('@keelgate/lib/api-host', () => ({ useApiHost: () => 'api.example.org' }));

let writes: unknown[];

function serve(
  mock: MockIntegration,
  source: Partial<WebhookSource> | number = {},
  write: () => Response = () => HttpResponse.json({ data: mock.integration }),
) {
  server.use(
    http.get('/api/integrations/:name', () => HttpResponse.json({ data: mock.integration })),
    http.get('/api/integrations/:name/members', ({ request }) =>
      HttpResponse.json({ data: membersPage(mock, new URL(request.url).searchParams) }),
    ),
    http.get('/api/trigger-sources', () =>
      typeof source === 'number'
        ? HttpResponse.json({ code: 'forbidden', message: 'no' }, { status: source })
        : HttpResponse.json({ data: [sourceOf(mock, source)] }),
    ),
    http.put('/api/integrations/:name/credentials', async ({ request }) => {
      writes.push(await request.json());
      return write();
    }),
  );
}

const open = (mock: MockIntegration) =>
  renderWithProviders(<IntegrationDetailPage name={mock.integration.name} />);

const webhook = `https://api.example.org${CONSOLE_SLACK.integration.webhook_path}`;

beforeEach(() => {
  writes = [];
});

describe('the first event', () => {
  it('waits for it with the address, and tells how to verify it in Slack', async () => {
    serve(CONSOLE_SLACK, NO_EVENTS);
    open(CONSOLE_SLACK);

    expect(await screen.findByText('Waiting for the first event')).toBeVisible();
    expect(screen.getByRole('button', { name: `Copy Webhook URL: ${webhook}` })).toBeVisible();
    expect(screen.getByText(/Verify the address in Slack/)).toBeVisible();
  });

  it('shows when the last one arrived, and no address', async () => {
    serve(CONSOLE_SLACK);
    open(CONSOLE_SLACK);

    expect(await screen.findByText(/^Last event received/)).toBeVisible();
    expect(screen.queryByRole('button', { name: /Copy Webhook URL/ })).not.toBeInTheDocument();
  });

  it('says why the last delivery was refused', async () => {
    serve(CONSOLE_SLACK, {
      last_accepted_at: '2026-12-01T00:00:00Z',
      rejection_count: 2,
      last_rejection_at: '2026-12-02T00:00:00Z',
      last_rejection_reason: 'invalid signature',
    });
    open(CONSOLE_SLACK);

    expect(await screen.findByText(/The last delivery was refused/)).toHaveTextContent(
      'invalid signature',
    );
  });

  it('keeps the status dot in one item with its sentence, apart from the button', async () => {
    serve(CONSOLE_SLACK, NO_EVENTS);
    open(CONSOLE_SLACK);

    // The row wraps item by item: a dot of its own would be left alone on a narrow screen.
    const sentence = await screen.findByText('Waiting for the first event');
    const item = sentence.parentElement!;
    expect(item.firstElementChild).toHaveAttribute('aria-hidden');
    expect(item).not.toContainElement(screen.getByRole('button', { name: 'Check again' }));
  });

  it('says so when the reader may not read triggers', async () => {
    serve(CONSOLE_SLACK, 403);
    open(CONSOLE_SLACK);

    expect(await screen.findByText(/needs permission to read triggers/)).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Check again' })).not.toBeInTheDocument();
  });
});

describe('a console integration of a form', () => {
  it('names the permissions the token lacks, and offers no linking without a client', async () => {
    serve(WARNED_GITLAB);
    open(WARNED_GITLAB);

    expect(await screen.findByText(/write_repository, mcp/)).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: 'Edit' }));
    expect(screen.getByRole('switch', { name: /Account linking/ })).toBeDisabled();
    expect(screen.queryByRole('switch', { name: /Write results back/ })).not.toBeInTheDocument();
  });

  const replace = async (item: string) => {
    await userEvent.click(await screen.findByRole('button', { name: 'Replace credential' }));
    await userEvent.click(await screen.findByRole('menuitem', { name: item }));
  };

  it('replaces the token and drops it', async () => {
    serve(CONSOLE_SLACK);
    open(CONSOLE_SLACK);
    await replace('Replace bot token');
    await userEvent.type(screen.getByLabelText('New Bot User OAuth Token'), 'example-new-token');
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(writes).toEqual([{ version: 3, token: 'example-new-token' }]);
    expect(document.body.innerHTML).not.toContain('example-new-token');
  });

  it('replaces the sign-in client', async () => {
    serve(CONSOLE_SLACK);
    open(CONSOLE_SLACK);
    await replace('Replace client id and secret');
    expect(screen.getByLabelText('Client ID')).toHaveValue('example-client-id');
    await userEvent.type(screen.getByLabelText('New Client Secret'), 'example-client-secret');
    await userEvent.click(screen.getByRole('button', { name: 'Save client' }));

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(writes).toEqual([
      { version: 3, client_id: 'example-client-id', client_secret: 'example-client-secret' },
    ]);
  });

  it('says at the field that the new token is of another workspace', async () => {
    serve(CONSOLE_SLACK, {}, () =>
      HttpResponse.json(
        {
          code: 'integration_check_failed',
          message: 'token: this credential belongs to another account',
          details: { field: 'token', reason: 'different_account' },
        },
        { status: 400 },
      ),
    );
    open(CONSOLE_SLACK);
    await replace('Replace bot token');
    await userEvent.type(screen.getByLabelText('New Bot User OAuth Token'), 'example-new-token');
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));

    await waitFor(() =>
      expect(screen.getByLabelText('New Bot User OAuth Token')).toHaveAccessibleDescription(
        'This token is of another Slack workspace.',
      ),
    );
  });
});
