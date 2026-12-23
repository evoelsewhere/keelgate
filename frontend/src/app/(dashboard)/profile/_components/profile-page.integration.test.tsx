/** Integration tests for the profile page, with the linked accounts BFF served by MSW. */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import type { IntegrationLink } from '@keelgate/shared/api';
import { ProfilePage } from './profile-page';
import type { ProfilePageProps } from './profile-page';
import {
  EXPLAIN,
  EXPLAIN_EMPTY,
  EXPLAIN_FAILED,
  LINKS,
  LINKS_MATCHED_BY_EMAIL,
  PERSON,
  TOKENS_EMPTY,
  TOKENS_FAILED,
  TOKENS_OK,
} from './profile-mock-data';

const refresh = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ refresh }) }));

function serveLinks(links: IntegrationLink[]) {
  server.use(http.get('/api/integration-links', () => HttpResponse.json({ data: links })));
}

function renderProfile(props: Partial<ProfilePageProps> = {}, scopes?: string[]) {
  return renderWithProviders(
    <ProfilePage {...PERSON} explain={{ ok: true, data: EXPLAIN }} tokens={TOKENS_OK} {...props} />,
    { scopes },
  );
}

afterEach(() => {
  vi.unstubAllGlobals();
  refresh.mockReset();
});

describe('ProfilePage', () => {
  it('shows the person, a linked account and an account to link', async () => {
    serveLinks(LINKS);
    renderProfile();

    expect(screen.getByRole('heading', { name: 'Dev Operator' })).toBeVisible();
    expect(screen.getByText('usr_42b7e9c1')).toBeVisible();
    expect(await screen.findByText('dev-operator')).toBeVisible();
    expect(screen.getByRole('button', { name: /^Unlink GitHub/ })).toBeVisible();
    expect(screen.getByRole('button', { name: 'Link Slack account in Engineering' })).toBeVisible();
  });

  it('offers the link to a person matched by email', async () => {
    serveLinks(LINKS_MATCHED_BY_EMAIL);
    renderProfile();

    expect(await screen.findByText(/Matched by email as/)).toHaveTextContent(
      'Matched by email as Dev Operator',
    );
    expect(screen.getByRole('button', { name: 'Link Slack account in Engineering' })).toBeVisible();
  });

  it('sends the browser to the sign-in page the start route returns', async () => {
    const assign = vi.fn();
    vi.stubGlobal('location', { ...window.location, assign });
    serveLinks(LINKS);
    server.use(
      http.post('/api/integrations/slack-engineering/link/start', () =>
        HttpResponse.json({ data: { authorize_url: 'https://slack.test/authorize?state=s' } }),
      ),
    );
    renderProfile();

    await userEvent.click(
      await screen.findByRole('button', { name: 'Link Slack account in Engineering' }),
    );

    await waitFor(() =>
      expect(assign).toHaveBeenCalledWith('https://slack.test/authorize?state=s'),
    );
    expect(screen.getByRole('button', { name: 'Waiting for Slack…' })).toBeDisabled();
    // Nothing else starts while the browser is leaving.
    expect(screen.getByRole('button', { name: /^Unlink GitHub/ })).toBeDisabled();
  });

  it('does not follow a sign-in address that is not http or https', async () => {
    const assign = vi.fn();
    vi.stubGlobal('location', { ...window.location, assign });
    serveLinks(LINKS);
    server.use(
      http.post('/api/integrations/slack-engineering/link/start', () =>
        HttpResponse.json({ data: { authorize_url: 'javascript:alert(1)' } }),
      ),
    );
    renderProfile();

    await userEvent.click(
      await screen.findByRole('button', { name: 'Link Slack account in Engineering' }),
    );

    expect(await screen.findByText('Could not start the sign-in. Try again.')).toBeVisible();
    expect(assign).not.toHaveBeenCalled();
  });

  it('says so when the sign-in cannot be started', async () => {
    serveLinks(LINKS);
    server.use(
      http.post('/api/integrations/slack-engineering/link/start', () =>
        HttpResponse.json({ code: 'linking_not_supported', message: 'no' }, { status: 409 }),
      ),
    );
    renderProfile();

    await userEvent.click(
      await screen.findByRole('button', { name: 'Link Slack account in Engineering' }),
    );

    expect(await screen.findByText('Linking is not available for this integration.')).toBeVisible();
    expect(screen.getByRole('button', { name: 'Link Slack account in Engineering' })).toBeEnabled();
  });

  it('unlinks only after the confirmation and reads the list again', async () => {
    let links = LINKS;
    let removed = '';
    server.use(
      http.get('/api/integration-links', () => HttpResponse.json({ data: links })),
      http.delete('/api/integrations/:name/link', ({ params }) => {
        removed = String(params.name);
        links = links.map((l) => ({ ...l, state: 'none', external_display_name: undefined }));
        return new HttpResponse(null, { status: 204 });
      }),
    );
    renderProfile();

    await userEvent.click(await screen.findByRole('button', { name: /^Unlink GitHub/ }));
    expect(removed).toBe('');

    const dialog = await screen.findByRole('dialog', { name: 'Unlink dev-operator on GitHub?' });
    expect(within(dialog).getByText(/no longer matched to you through this link\.$/)).toBeVisible();
    await userEvent.click(within(dialog).getByRole('button', { name: 'Unlink' }));

    expect(
      await screen.findByRole('button', { name: 'Link GitHub account in example-org' }),
    ).toBeVisible();
    expect(removed).toBe('github-example-org');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('shows the result of a sign-in that just returned, once', async () => {
    window.history.replaceState(null, '', '/profile?linked=github-example-org');
    serveLinks(LINKS);
    renderProfile({ notice: { linked: 'github-example-org' } });

    expect(await screen.findByText('GitHub account linked as dev-operator.')).toBeVisible();
    expect(window.location.search).toBe('');
  });

  it('says nothing about a link the list does not show', async () => {
    serveLinks(LINKS);
    renderProfile({ notice: { linked: 'slack-engineering' } });

    expect(
      await screen.findByRole('button', { name: 'Link Slack account in Engineering' }),
    ).toBeVisible();
    expect(screen.queryByText(/account linked/)).not.toBeInTheDocument();
  });

  it('opens the confirmation clean after an unlink that failed', async () => {
    serveLinks(LINKS);
    server.use(
      http.delete('/api/integrations/:name/link', () => new HttpResponse(null, { status: 500 })),
    );
    renderProfile();

    await userEvent.click(await screen.findByRole('button', { name: /^Unlink GitHub/ }));
    let dialog = await screen.findByRole('dialog');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Unlink' }));
    await within(dialog).findByText('Could not unlink the account. Try again.');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));

    await userEvent.click(await screen.findByRole('button', { name: /^Unlink GitHub/ }));
    dialog = await screen.findByRole('dialog');
    expect(within(dialog).queryByText(/Could not unlink/)).not.toBeInTheDocument();
  });

  it.each([
    ['account_already_linked', 'That account is already linked to another person.'],
    ['something_new', 'Could not link the account. Try again.'],
    ['__proto__', 'Could not link the account. Try again.'],
  ])('explains a sign-in that came back refused with %s', async (code, line) => {
    serveLinks(LINKS);
    renderProfile({ notice: { error: code } });

    expect(await screen.findByText(line)).toBeVisible();
  });

  it('says the linked accounts did not load, and reads them again', async () => {
    server.use(http.get('/api/integration-links', () => new HttpResponse(null, { status: 503 })));
    renderProfile();

    expect(await screen.findByText('Could not load linked accounts. Try again.')).toBeVisible();
    serveLinks(LINKS);
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByText('dev-operator')).toBeVisible();
  });

  it('leaves linked accounts out where no integration offers linking', async () => {
    serveLinks([]);
    renderProfile();

    await waitFor(() => expect(screen.queryByText('Linked accounts')).not.toBeInTheDocument());
  });

  it('lists permissions by resource with where each comes from', () => {
    serveLinks([]);
    renderProfile();

    expect(screen.getByText('platform:agents')).toBeVisible();
    expect(screen.getAllByText('Role platform-admin, Role agent-operator').length).toBeGreaterThan(
      0,
    );
    expect(screen.getAllByTitle('grt_7c20e5a4')[0]).toHaveTextContent('Direct grant');
    expect(screen.queryByText('grt_7c20e5a4')).not.toBeInTheDocument();
  });

  it('keeps the session’s own permissions when roles and grants cannot be read', async () => {
    serveLinks([]);
    renderProfile({ explain: EXPLAIN_FAILED }, ['agents:read', 'triggers:read']);

    expect(screen.getByText('Could not load roles and grants. Try again.')).toBeVisible();
    expect(screen.getByText('agents')).toBeVisible();
    expect(screen.getAllByText('Source not known')).toHaveLength(2);
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(refresh).toHaveBeenCalled();
  });

  it('lists the keys that are not revoked, an expired one with its date', () => {
    serveLinks([]);
    renderProfile();

    expect(screen.getByText('ci-release-bot')).toBeVisible();
    expect(screen.getByText('Expired')).toBeVisible();
    expect(screen.getByText(/^Ended/)).toBeVisible();
    expect(screen.getByRole('link', { name: 'Manage API keys' })).toHaveAttribute(
      'href',
      '/model-gateway/keys',
    );
  });

  it('says the keys did not load in their section only', () => {
    serveLinks([]);
    renderProfile({ tokens: TOKENS_FAILED });

    expect(screen.getByText('Could not load API keys. Try again.')).toBeVisible();
    expect(screen.getByText('platform:agents')).toBeVisible();
  });

  it('says so where the person has no permissions and no keys', () => {
    serveLinks([]);
    renderProfile({ explain: { ok: true, data: EXPLAIN_EMPTY }, tokens: TOKENS_EMPTY });

    expect(screen.getByText(/You have no permissions yet/)).toBeVisible();
    expect(screen.getByText('You have no API keys.')).toBeVisible();
  });

  it('says what signing out of this session does, and signs out', async () => {
    // The sign-out reads the address as its base, then writes where to go.
    vi.stubGlobal('location', { ...window.location, href: 'http://localhost:3000/profile' });
    serveLinks([]);
    server.use(http.post('/api/auth/logout', () => new HttpResponse(null, { status: 204 })));
    renderProfile();

    expect(screen.getByText(/Your other browsers, your API keys/)).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: 'Sign out of this browser' }));
    await waitFor(() => expect(window.location.href).toBe('/login'));
  });
});
