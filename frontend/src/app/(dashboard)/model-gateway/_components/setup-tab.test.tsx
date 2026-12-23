import { afterEach, describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import { SetupTab, type SetupTabProps } from './setup-tab';

function view(over: Partial<SetupTabProps> = {}) {
  renderWithProviders(<SetupTab scopes={['inference:invoke']} create={vi.fn()} {...over} />);
}

const tab = (name: string) => screen.getByRole('tab', { name });

afterEach(() => window.history.replaceState(null, '', '/'));

describe('SetupTab', () => {
  it('leads through a key, a tool and a check in the logs', () => {
    view();
    expect(screen.getByRole('heading', { level: 1, name: 'Set up a tool' })).toBeInTheDocument();
    expect(screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent)).toEqual([
      'Create an API key',
      'Configure your tool',
      'Check that it works',
    ]);
    expect(screen.getByRole('link', { name: 'Open logs' })).toHaveAttribute(
      'href',
      '/model-gateway/logs',
    );
  });

  it('opens the create wizard from the first step', async () => {
    view();
    await userEvent.click(screen.getByRole('button', { name: 'Create key' }));
    expect(screen.getByRole('dialog')).toBeInTheDocument();
  });

  it('keeps the chosen tool in the address', async () => {
    view();
    expect(tab('Claude Code')).toHaveAttribute('aria-selected', 'true');
    await userEvent.click(tab('Codex CLI'));
    expect(window.location.search).toBe('?tool=codex');
    expect(screen.getByText(/base_url = /)).toBeInTheDocument();
  });

  it('opens on the tool of the address, and on the first for a name it does not know', () => {
    view({ initialTool: 'vscode' });
    expect(tab('VS Code')).toHaveAttribute('aria-selected', 'true');
  });

  it('falls back to Claude Code for an unknown tool', () => {
    view({ initialTool: 'vim' });
    expect(tab('Claude Code')).toHaveAttribute('aria-selected', 'true');
  });

  it.each([
    [[], /no permissions to give a key/],
    [null, /did not load/],
  ])('says why there is no Create key when the permissions are %j', (scopes, reason) => {
    view({ scopes });
    expect(screen.getByText(reason)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Create key' })).not.toBeInTheDocument();
    // The other steps stay readable.
    expect(screen.getByText(/export ANTHROPIC_BASE_URL/)).toBeInTheDocument();
  });
});
