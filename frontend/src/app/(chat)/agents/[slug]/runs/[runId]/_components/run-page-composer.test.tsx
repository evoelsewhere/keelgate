/** What the run page does with a message that is being written when the run ends. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import type { RunState } from '../_types';

vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: vi.fn() }),
  useSearchParams: () => new URLSearchParams(),
}));
const ctx = vi.hoisted(() => ({ value: {} as Record<string, unknown> }));
vi.mock('../_context/run-context', () => ({
  useRunContext: () => ctx.value,
  useLiveTurns: () => ctx.value,
}));
vi.mock('../_hooks/use-run-grades', () => ({ useRunGrades: () => null }));
vi.mock('../_hooks/use-run-read', () => ({ useRunRead: () => ({ data: null, reload: vi.fn() }) }));
import { RunPage } from './run-page';

function serve(state: RunState, over: Record<string, unknown> = {}) {
  ctx.value = {
    runId: 'run-1',
    slug: 'coder',
    runState: state,
    run: { id: 'run-1', state, created_at: '2026-10-14T08:00:00Z', sources: [] },
    agentType: { id: 'at', name: 'Coder', slug: 'coder', can_run: false },
    turns: [],
    spentUsd: 0,
    canSteer: true,
    earlierRuns: [],
    earlierRunsError: null,
    connectionStatus: 'open',
    loadError: null,
    refusedAsEnded: false,
    returned: null,
    addHumanMessage: vi.fn(),
    ...over,
  };
}
const field = () => screen.queryByRole('textbox', { name: 'Message Coder' });

beforeEach(() => {
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  );
});

describe('A message being written when the run ends', () => {
  it('stays, closed for sending, with the way to a new run', async () => {
    serve('idle');
    const { rerender } = renderWithProviders(<RunPage />);
    await userEvent.type(field()!, 'Take B');
    serve('completed');
    rerender(<RunPage />);
    expect(field()).toHaveTextContent('Take B');
    expect(screen.getByText('This run has ended.')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'New run' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Send' })).toBeDisabled();
    await userEvent.type(field()!, '{Enter}');
    expect(ctx.value.addHumanMessage).not.toHaveBeenCalled();
    // An emptied field is still the one the reader is in.
    await userEvent.clear(field()!);
    expect(field()).toBeInTheDocument();
  });

  it('leaves no composer when nothing was being written', async () => {
    serve('idle');
    const { rerender } = renderWithProviders(<RunPage />);
    await userEvent.type(field()!, 'Yes{Enter}');
    expect(ctx.value.addHumanMessage).toHaveBeenCalledWith('Yes');
    serve('completed');
    rerender(<RunPage />);
    expect(field()).toBeNull();
  });

  it('comes back when the run refuses it after its composer was gone', () => {
    serve('completed');
    const { rerender } = renderWithProviders(<RunPage />);
    expect(field()).toBeNull();
    serve('completed', {
      refusedAsEnded: true,
      returned: {
        draft: { text: 'Ask @jira', mentions: [{ id: 'tool:jira', label: 'jira', start: 4 }] },
        error: null,
      },
    });
    rerender(<RunPage />);
    expect(field()).toHaveTextContent('Ask @jira');
  });
});
