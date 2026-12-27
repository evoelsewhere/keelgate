/** Integration tests for connecting the providers with a form, with the BFF served by MSW. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import type { FormProvider, IntegrationSetup } from '@keelgate/shared/api';
import { IntegrationsPage } from './integrations-page';
import { DEFAULT_INTEGRATIONS, formSetup, fromForm, listOf } from './integrations-mock-data';

const push = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ push }) }));

let started: { path: string; body: unknown }[];
let finished: { path: string; body: unknown }[];

function serve({
  setups = [] as IntegrationSetup[],
  finish = (provider: FormProvider) =>
    HttpResponse.json({
      data: { status: 'connected', integration: fromForm(provider).integration, warnings: [] },
    }) as Response,
} = {}) {
  server.use(
    http.get('/api/integrations', () => HttpResponse.json({ data: listOf(DEFAULT_INTEGRATIONS) })),
    http.get('/api/integrations/setups', () => HttpResponse.json({ data: { setups } })),
    http.post('/api/integration-setups/:provider', async ({ request, params }) => {
      started.push({ path: new URL(request.url).pathname, body: await request.json() });
      return HttpResponse.json(
        { data: formSetup(params.provider as FormProvider) },
        { status: 201 },
      );
    }),
    http.post('/api/integration-setups/:provider/:id/finish', async ({ request, params }) => {
      finished.push({ path: new URL(request.url).pathname, body: await request.json() });
      return finish(params.provider as FormProvider);
    }),
  );
}

const refused = (status: number, field: string, reason: string, scopes?: string[]) => () =>
  HttpResponse.json(
    {
      code: 'integration_check_failed',
      message: `${field}: refused`,
      details: { field, reason, ...(scopes && { scopes }) },
    },
    { status },
  );

beforeEach(() => {
  started = [];
  finished = [];
  push.mockReset();
});

const click = async (name: string) => userEvent.click(await screen.findByRole('button', { name }));
const fill = (label: string, value: string) => userEvent.type(screen.getByLabelText(label), value);

/** From the list to the form of a provider. */
async function open(label: string) {
  renderWithProviders(<IntegrationsPage />);
  await click('Connect');
  await click(`Connect ${label}`);
  await click('Continue');
}

const FORMS = [
  {
    provider: 'slack' as const,
    label: 'Slack',
    typed: {
      'Bot User OAuth Token': 'example-bot-token',
      'Signing Secret': '0123456789abcdef0123456789abcdef',
    },
    sent: {
      token: 'example-bot-token',
      webhook_secret: '0123456789abcdef0123456789abcdef',
      tools: true,
      feedback: true,
    },
  },
  {
    provider: 'gitlab' as const,
    label: 'GitLab',
    typed: {
      'Group path': '/example-org/platform/',
      'Address of a self-hosted GitLab': 'https://gitlab.example.org',
      'Service account token': 'example-token',
      'Webhook signing token': 'whsec_exampleexample',
      'Application ID': 'app-id',
      'Application secret': 'app-secret',
    },
    sent: {
      group: 'example-org/platform',
      address: 'https://gitlab.example.org',
      token: 'example-token',
      webhook_secret: 'whsec_exampleexample',
      client_id: 'app-id',
      client_secret: 'app-secret',
      tools: true,
    },
  },
  {
    provider: 'plane' as const,
    label: 'Plane',
    typed: {
      'Workspace slug': 'example',
      'API token': 'example-token',
      'Webhook secret': 'example-webhook-secret',
    },
    sent: {
      workspace: 'example',
      token: 'example-token',
      webhook_secret: 'example-webhook-secret',
      tools: true,
    },
  },
  {
    provider: 'atlassian' as const,
    label: 'Atlassian',
    typed: {
      Site: 'https://Example-Org.atlassian.net/',
      'API key': 'example-key',
      'Webhook secret': 'example-webhook-secret',
    },
    sent: {
      site: 'example-org.atlassian.net',
      token: 'example-key',
      webhook_secret: 'example-webhook-secret',
      tools: true,
    },
  },
  {
    provider: 'servicenow' as const,
    label: 'ServiceNow',
    typed: {
      Instance: 'https://Example.service-now.com/',
      'Client ID': 'example-client',
      'Client secret': 'example-client-secret',
    },
    sent: {
      site: 'example.service-now.com',
      client_id: 'example-client',
      token: 'example-client-secret',
      tools: true,
    },
  },
];

describe('connecting a provider with a form', () => {
  it.each(FORMS)(
    'sends the values of $label and opens the integration',
    async ({ provider, label, typed, sent }) => {
      serve();
      await open(label);
      for (const [field, value] of Object.entries(typed)) {
        await userEvent.type(await screen.findByLabelText(field), value);
      }
      await click('Connect');

      await waitFor(() => expect(push).toHaveBeenCalledWith(`/integrations/${provider}-example`));
      const { id } = formSetup(provider);
      expect(started).toEqual([
        { path: `/api/integration-setups/${provider}`, body: { name: provider } },
      ]);
      expect(finished).toEqual([
        { path: `/api/integration-setups/${provider}/${id}/finish`, body: sent },
      ]);
      // The dialog is gone, and with it every credential.
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
      for (const input of document.querySelectorAll('input')) {
        expect(input.value).not.toContain('example');
      }
    },
  );

  it('shows the addresses to copy and the link that creates the Slack app', async () => {
    serve();
    await open('Slack');

    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByRole('link', { name: 'Create the app in Slack' })).toHaveAttribute(
      'href',
      formSetup('slack').create_url,
    );
  });

  it('continues an unfinished setup with its values, and starts none', async () => {
    serve({ setups: [formSetup('gitlab')] });
    renderWithProviders(<IntegrationsPage />);
    await click('Continue gitlab-example');

    const { webhook_url, callback_url } = formSetup('gitlab');
    expect(screen.getByRole('button', { name: `Copy Webhook URL: ${webhook_url}` })).toBeVisible();
    expect(
      screen.getByRole('button', { name: `Copy Redirect URI: ${callback_url}` }),
    ).toBeVisible();
    expect(started).toEqual([]);
  });

  it('asks the provider nothing while a value has the wrong form', async () => {
    serve({ setups: [formSetup('slack')] });
    renderWithProviders(<IntegrationsPage />);
    await click('Continue slack-example');
    await fill('Signing Secret', 'too-short');
    await click('Connect');

    expect(screen.getByText(/The signing secret is 32 characters/)).toBeVisible();
    expect(screen.getByText('Paste the Bot User OAuth Token.')).toBeVisible();
    expect(screen.getByLabelText('Bot User OAuth Token')).toHaveFocus();
    expect(finished).toEqual([]);
  });

  it.each([
    {
      status: 400,
      field: 'token',
      reason: 'missing_scope',
      scopes: ['read_api'],
      at: 'Service account token',
      words: /The token lacks read_api/,
    },
    {
      status: 400,
      field: 'group',
      reason: 'not_found',
      at: 'Group path',
      words: 'The token finds no group at this path.',
    },
    {
      status: 502,
      field: 'address',
      reason: 'unreachable',
      at: 'Address of a self-hosted GitLab',
      words: /GitLab did not answer as expected/,
    },
  ])('says $reason at the field $field', async ({ status, field, reason, scopes, at, words }) => {
    serve({ setups: [formSetup('gitlab')], finish: refused(status, field, reason, scopes) });
    renderWithProviders(<IntegrationsPage />);
    await click('Continue gitlab-example');
    await fill('Group path', 'example-org');
    await fill('Service account token', 'example-token');
    await fill('Webhook signing token', 'whsec_exampleexample');
    await click('Connect');

    const input = screen.getByLabelText(at);
    await waitFor(() => expect(input).toHaveAccessibleDescription(words));
    expect(input).toHaveFocus();
    // What was typed stays, to be corrected.
    expect(screen.getByLabelText('Service account token')).toHaveValue('example-token');
    expect(push).not.toHaveBeenCalled();
  });

  it('keeps a typed secret out of an error message', async () => {
    serve({
      setups: [formSetup('plane')],
      finish: () =>
        HttpResponse.json(
          { code: 'conflict', message: 'the host is served already: example-token' },
          { status: 409 },
        ),
    });
    renderWithProviders(<IntegrationsPage />);
    await click('Continue plane-example');
    await fill('Workspace slug', 'example');
    await fill('API token', 'example-token');
    await fill('Webhook secret', 'example-webhook-secret');
    await click('Connect');

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'The host is served already: [redacted]',
    );
  });

  it('says at the name that it is taken', async () => {
    serve();
    server.use(
      http.post('/api/integration-setups/:provider', () =>
        HttpResponse.json(
          { code: 'conflict', message: 'the name "slack" is used already' },
          { status: 409 },
        ),
      ),
    );
    await open('Slack');

    await waitFor(() =>
      expect(screen.getByLabelText('Name')).toHaveAccessibleDescription(
        'The name "slack" is used already',
      ),
    );
  });
});
