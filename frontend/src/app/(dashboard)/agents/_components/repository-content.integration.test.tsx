/** The organization's default and one agent's choice, against a mocked BFF. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { AgentDefaultsButton, RepositoryContentSetting } from './repository-content';

let sent: unknown[];

beforeEach(() => {
  sent = [];
  server.use(
    http.get('/api/agent-defaults', () =>
      HttpResponse.json({ data: { repository_content: true } }),
    ),
    http.put('/api/agent-defaults', async ({ request }) => {
      sent.push(await request.json());
      return HttpResponse.json({ data: { repository_content: false } });
    }),
  );
});

describe('RepositoryContentSetting', () => {
  it('names the default it takes, and chooses on, off or the default again', async () => {
    const onChange = vi.fn();
    renderWithProviders(
      <RepositoryContentSetting value={false} framework="claude-code" onChange={onChange} />,
    );

    expect(screen.getByText(/Claude Code still finds the skills/)).toBeVisible();
    await userEvent.click(await screen.findByRole('button', { name: 'Organization default (on)' }));

    expect(onChange).toHaveBeenCalledWith(null);
  });
});

describe('AgentDefaultsButton', () => {
  const open = () => userEvent.click(screen.getByRole('button', { name: 'Defaults' }));

  it('saves the organization default', async () => {
    renderWithProviders(<AgentDefaultsButton />, { scopes: ['agents:types:write'] });
    await open();

    await userEvent.click(await screen.findByRole('switch'));
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));

    expect(sent).toEqual([{ repository_content: false }]);
  });

  it('only shows it to a person without the scope', async () => {
    renderWithProviders(<AgentDefaultsButton />, { scopes: ['agents:types:read'] });
    await open();

    expect(await screen.findByText('Use what the repository brings: on')).toBeVisible();
    expect(screen.queryByRole('switch')).not.toBeInTheDocument();
  });
});
