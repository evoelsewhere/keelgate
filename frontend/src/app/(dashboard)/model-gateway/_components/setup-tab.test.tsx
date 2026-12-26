import { afterEach, describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import { SetupTab, type SetupTabProps } from './setup-tab';
import { SETUP_MODELS, SETUP_SCOPES } from './gateway-mock-data';

function view(over: Partial<SetupTabProps> = {}) {
  renderWithProviders(
    <SetupTab scopes={SETUP_SCOPES} models={SETUP_MODELS} create={vi.fn()} {...over} />,
  );
}

const choice = (name: string) => screen.getByRole('button', { name });
const createButton = () =>
  screen.queryByRole('button', { name: 'Create key and show the command' });
const models = () =>
  Array.from(screen.getByRole<HTMLSelectElement>('combobox', { name: /Model/ }).options).map(
    (o) => o.text,
  );
const openManual = () => userEvent.click(screen.getByRole('button', { name: 'Set it up by hand' }));

afterEach(() => window.history.replaceState(null, '', '/'));

describe('SetupTab', () => {
  it('leads through a tool, a command and the first request', () => {
    view();
    expect(screen.getByRole('heading', { level: 1, name: 'Set up a tool' })).toBeInTheDocument();
    expect(screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent)).toEqual([
      'Choose your tool',
      'Run the command',
      'Check that it works',
    ]);
    expect(screen.getByText(/shown once. If you leave this page/)).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Open logs' })).toHaveAttribute(
      'href',
      '/model-gateway/logs',
    );
  });

  it('offers only the models of the tool’s provider, and keeps the tool in the address', async () => {
    view();
    expect(models()).toEqual(['Claude Sonnet 4.6']);
    await userEvent.click(choice('Codex CLI'));
    expect(window.location.search).toBe('?tool=codex');
    expect(models()).toEqual(['GPT-5']);
    await userEvent.click(choice('Evo Harness'));
    expect(models()).toEqual(['MiMo V2.6 Pro']);
  });

  it('says which provider to add when there is no model', () => {
    view({ models: [] });
    expect(screen.getByText(/a provider added under Claude/)).toBeInTheDocument();
    expect(createButton()).not.toBeInTheDocument();
  });

  it('says which scope is missing and makes no key', () => {
    const create = vi.fn();
    view({ scopes: ['inference:invoke', 'inference:list'], create });
    expect(screen.getByText('inference:anthropic:use')).toBeInTheDocument();
    expect(screen.getByText(/An admin of your tenant can give it/)).toBeInTheDocument();
    expect(createButton()).toBeDisabled();
  });

  it.each([
    [{ scopes: [] }, /no permissions to give a key/],
    [{ scopes: null }, /permissions did not load/],
    [{ models: null }, /models did not load/],
  ])('says why no key can be made: %j', (over, reason) => {
    view(over);
    expect(screen.getByText(reason)).toBeInTheDocument();
    expect(createButton()).not.toBeInTheDocument();
  });

  it('keeps the files to edit under "Set it up by hand", with VS Code', async () => {
    view();
    expect(screen.queryByRole('tab', { name: 'VS Code' })).not.toBeInTheDocument();
    await openManual();
    await userEvent.click(screen.getByRole('tab', { name: 'VS Code' }));
    expect(window.location.search).toBe('?tool=vscode');
    await userEvent.click(screen.getByRole('button', { name: 'Create key' }));
    expect(screen.getByRole('dialog')).toBeInTheDocument();
  });

  it('opens the files for the VS Code address, and Claude Code for a name it does not know', () => {
    view({ initialTool: 'vscode' });
    expect(screen.getByRole('tab', { name: 'VS Code' })).toHaveAttribute('aria-selected', 'true');
    expect(choice('Claude Code')).toHaveAttribute('aria-pressed', 'true');
  });

  it('falls back to Claude Code for an unknown tool', () => {
    view({ initialTool: 'vim' });
    expect(choice('Claude Code')).toHaveAttribute('aria-pressed', 'true');
  });
});

describe('SetupTab effort', () => {
  it.each([
    ['claude-code', /\/effort/],
    ['codex', /model_reasoning_effort/],
    ['evo', /--thinking/],
  ])('says how to change the effort in %s', (tool, words) => {
    renderWithProviders(
      <SetupTab initialTool={tool} scopes={SETUP_SCOPES} models={SETUP_MODELS} create={vi.fn()} />,
    );
    expect(screen.getByText(words)).toBeInTheDocument();
  });

  it('says nothing about effort for a model without levels', () => {
    const models = SETUP_MODELS.map((m) => ({ ...m, efforts: [] }));
    renderWithProviders(<SetupTab scopes={SETUP_SCOPES} models={models} create={vi.fn()} />);
    expect(screen.queryByText(/how much the model thinks/)).toBeNull();
  });
});
