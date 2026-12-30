import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';

const AGENT = {
  id: 'at-1',
  slug: 'code-reviewer',
  can_edit: true,
  identity_mode: 'autonomous',
};
const ctx = vi.hoisted(() => ({ value: {} as Record<string, unknown> }));
vi.mock('../_context/run-context', () => ({ useRunContext: () => ctx.value }));

import { SaveCase } from './run-save-case';

beforeEach(() => {
  ctx.value = {
    agentType: AGENT,
    runState: 'completed',
    run: { id: 'run-1' },
    turns: [{ type: 'human', id: 't1', content: 'Review pull request 12', timestamp: '' }],
  };
});

describe('SaveCase', () => {
  it('opens the form with the first message and saves nothing by itself', async () => {
    let sent: unknown;
    server.use(
      http.post('/api/agents/types/at-1/evals/cases', async ({ request }) => {
        sent = await request.json();
        return HttpResponse.json({ id: 'case-1' }, { status: 201 });
      }),
    );
    renderWithProviders(<SaveCase />);
    await userEvent.click(screen.getByRole('button', { name: 'Save as case' }));
    const dialog = within(await screen.findByRole('dialog'));
    expect(dialog.getByLabelText('First message')).toHaveValue('Review pull request 12');
    expect(sent).toBeUndefined();
    await userEvent.type(dialog.getByLabelText('Name'), 'PR 12');
    await userEvent.type(dialog.getByLabelText('First message'), ' in change.diff');
    await userEvent.type(dialog.getByLabelText('Check command'), 'true');
    await userEvent.click(dialog.getByRole('button', { name: 'Save case' }));
    await waitFor(() =>
      expect(sent).toMatchObject({
        name: 'PR 12',
        message: 'Review pull request 12 in change.diff',
        from_run_id: 'run-1',
      }),
    );
    expect(await screen.findByRole('link', { name: 'Open evals' })).toHaveAttribute(
      'href',
      '/agents/code-reviewer?tab=evals',
    );
  });

  it.each([
    ['a run at work', { runState: 'active' }],
    ['a reader', { agentType: { ...AGENT, can_edit: false } }],
    ["a person's access", { agentType: { ...AGENT, identity_mode: 'delegated' } }],
    ['a trial', { agentType: { ...AGENT, slug: 'trial-0123456789abcdef0123' } }],
    ['an agent that was not read', { agentType: null }],
    ['a run without its messages', { run: { id: 'run-1', record_deleted_at: '2026-12-20' } }],
  ])('is not there for %s', (_what, over) => {
    ctx.value = { ...ctx.value, ...over };
    const { container } = renderWithProviders(<SaveCase />);
    expect(container.textContent).toBe('');
  });
});
