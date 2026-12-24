/** Integration tests for the open steps of a new install on the dashboard. */
import { describe, expect, it } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';

import { SetupSteps } from './setup-steps';

function serve({
  providers = [] as object[],
  integrations = [] as object[],
  agents = [] as object[],
  roles = [] as object[],
}) {
  server.use(
    http.get('/api/catalog/providers', () =>
      HttpResponse.json({ data: providers, api_authoring: true }),
    ),
    http.get('/api/integrations', () =>
      HttpResponse.json({ data: { integrations, apiAuthoring: true } }),
    ),
    http.get('/api/agents/types', () => HttpResponse.json({ data: agents })),
    http.get('/api/policy/roles', () => HttpResponse.json({ data: { roles } })),
    http.put('/api/preferences', () => new HttpResponse(null, { status: 204 })),
  );
}

describe('SetupSteps', () => {
  it('shows the open steps and leaves out the done one', async () => {
    serve({ integrations: [{ provider: 'github' }] });
    renderWithProviders(<SetupSteps />);

    expect(await screen.findByRole('link', { name: 'Add a model provider' })).toHaveAttribute(
      'href',
      '/model-gateway/catalog',
    );
    expect(screen.getByRole('link', { name: 'Create your first agent' })).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Connect GitHub' })).not.toBeInTheDocument();
  });

  it('shows a person only the steps they may do', async () => {
    serve({});
    renderWithProviders(<SetupSteps />, { scopes: ['agents:types:write'] });

    expect(await screen.findByRole('link', { name: 'Create your first agent' })).toBeVisible();
    expect(screen.queryByRole('link', { name: 'Add a model provider' })).not.toBeInTheDocument();
  });

  it.each(['agents:types:delegated:write', 'agents:types:autonomous:write'])(
    'offers a first agent to a person who holds only %s',
    async (scope) => {
      serve({});
      renderWithProviders(<SetupSteps />, { scopes: [scope] });

      expect(await screen.findByRole('link', { name: 'Create your first agent' })).toBeVisible();
    },
  );

  const ROLES_STEP = 'Give colleagues a role with a model scope';
  const role = (scopes: string[], reserved = false) => ({ role: 'r', scopes, reserved });

  it('ends with a role for colleagues while no role of their own has a model scope', async () => {
    serve({
      roles: [role(['inference:use'], true), role(['inference:invoke', 'agents:types:read'])],
    });
    renderWithProviders(<SetupSteps />);

    expect(await screen.findByRole('link', { name: ROLES_STEP })).toHaveAttribute(
      'href',
      '/policy/roles',
    );
    expect(screen.getAllByRole('link').at(-1)).toHaveTextContent(ROLES_STEP);
  });

  it.each(['inference:use', 'inference:anthropic:use'])(
    'takes the role step as done once a role holds %s',
    async (scope) => {
      serve({ roles: [role([scope])] });
      renderWithProviders(<SetupSteps />);

      expect(await screen.findByRole('link', { name: 'Create your first agent' })).toBeVisible();
      await waitFor(() =>
        expect(screen.queryByRole('link', { name: ROLES_STEP })).not.toBeInTheDocument(),
      );
    },
  );

  it('goes for good when dismissed', async () => {
    serve({});
    const user = userEvent.setup();
    renderWithProviders(<SetupSteps />);

    await user.click(await screen.findByRole('button', { name: 'Dismiss' }));

    await waitFor(() => expect(screen.queryByText('Finish setting up')).not.toBeInTheDocument());
  });

  it('offers no step it cannot check', async () => {
    server.use(http.get('/api/agents/types', () => HttpResponse.json({}, { status: 502 })));
    renderWithProviders(<SetupSteps />, { scopes: ['agents:types:write'] });

    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(screen.queryByText('Finish setting up')).not.toBeInTheDocument();
  });
});
