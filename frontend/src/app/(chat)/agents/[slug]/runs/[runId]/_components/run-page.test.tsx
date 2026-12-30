/** The run page's tabs: which one it opens on, what the address keeps, and which are left out. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { act, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import type { RunState, Turn } from '../_types';

const nav = vi.hoisted(() => ({ listeners: new Set<() => void>() }));
vi.mock('next/navigation', async () => {
  const { useSyncExternalStore } = await import('react');
  return {
    useRouter: () => ({ push: vi.fn() }),
    // As Next does, it hears of what the history API changes.
    useSearchParams: () =>
      new URLSearchParams(
        useSyncExternalStore(
          (listener) => {
            nav.listeners.add(listener);
            return () => nav.listeners.delete(listener);
          },
          () => window.location.search,
        ),
      ),
  };
});
const ctx = vi.hoisted(() => ({ value: {} as Record<string, unknown> }));
vi.mock('../_context/run-context', () => ({
  useRunContext: () => ctx.value,
  useLiveTurns: () => ctx.value,
}));
vi.mock('../_hooks/use-run-grades', () => ({ useRunGrades: () => null }));
vi.mock('../_hooks/use-run-read', () => ({ useRunRead: () => ({ data: null, reload: vi.fn() }) }));
vi.mock('./run-composer', async () => {
  const { Input } = await import('@keelgate/hades');
  return { Composer: () => <Input aria-label="Message" /> };
});
import { RunPage } from './run-page';

const tool = (id: string, name: string, input: Record<string, unknown>, status = 'done') => ({
  kind: 'tool' as const,
  tool: { id, name, input, status: status as 'done', result: 'x', startedAt: 1, endedAt: 2 },
});
const TURNS: Turn[] = [
  { type: 'human', id: 'h', content: 'Fix it', timestamp: '09:00:00' },
  {
    type: 'agent',
    id: 'a',
    timestamp: '',
    elements: [
      { kind: 'text', content: 'First I look.' },
      tool('t1', 'Bash', { command: 'go test' }, 'error'),
      tool('e1', 'Edit', { file_path: 'x/a.go', old_string: 'a', new_string: 'b' }),
      { kind: 'text', content: 'It is **fixed**.' },
    ],
  },
];

function serve(state: RunState, turns: Turn[] = TURNS) {
  ctx.value = {
    runId: 'run-1',
    slug: 'coder',
    runState: state,
    run: {
      id: 'run-1',
      state,
      created_at: '2026-10-14T08:00:00Z',
      started_at: '2026-10-14T08:00:00Z',
      completed_at: '2026-10-14T08:09:00Z',
      sources: [],
    },
    agentType: { id: 'at', name: 'Coder', slug: 'coder', can_run: true },
    turns,
    isStreaming: false,
    spentUsd: 0.1,
    canSteer: true,
    earlierRuns: [],
    earlierRunsError: null,
    connectionStatus: 'open',
    loadError: null,
  };
}

const visit = (query: string) =>
  window.history.replaceState(null, '', `/agents/coder/runs/run-1${query}`);
const tab = (name: RegExp) => screen.getByRole('tab', { name });
const open = () => screen.getByRole('tab', { selected: true }).textContent;
const query = () => new URLSearchParams(window.location.search);

beforeEach(() => {
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  );
  Element.prototype.scrollIntoView = vi.fn();
  vi.restoreAllMocks();
  visit('');
  for (const method of ['pushState', 'replaceState'] as const) {
    const write = window.history[method].bind(window.history);
    vi.spyOn(window.history, method).mockImplementation((...args) => {
      write(...args);
      nav.listeners.forEach((listener) => listener());
    });
  }
});

describe('RunPage tabs', () => {
  it.each([
    ['completed', 'Result'],
    ['failed', 'Result'],
    ['idle', 'Result'],
    ['active', 'Activity 2'],
    ['pending', 'Activity 2'],
  ] as const)('opens a run that is %s on %s', (state, name) => {
    serve(state);
    renderWithProviders(<RunPage />);
    expect(open()).toBe(name);
  });

  it('opens a waiting conversation of the chat page where it stands', () => {
    serve('idle');
    renderWithProviders(<RunPage pane={() => null} />);
    expect(open()).toBe('Activity 2');
  });

  it('stays where the reader is when the run ends, and points to the result', async () => {
    serve('active');
    const { rerender } = renderWithProviders(<RunPage />);
    expect(screen.getByRole('textbox', { name: 'Message' })).toBeInTheDocument();
    serve('completed');
    rerender(<RunPage />);
    expect(open()).toBe('Activity 2');
    expect(screen.queryByRole('textbox', { name: 'Message' })).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: 'See the result' }));
    expect(open()).toBe('Result');
    expect(screen.getByRole('tabpanel')).toHaveTextContent('It is fixed.');
  });

  it('holds the composer inside what scrolls, so that the wheel works over it and beside it', () => {
    serve('active');
    renderWithProviders(<RunPage />);
    const scroller = screen.getByRole('tabpanel').closest<HTMLElement>('.overflow-y-auto');
    expect(scroller).toContainElement(screen.getByRole('textbox', { name: 'Message' }));
  });

  it('keeps the tab in the address beside what else is there, and reads it from a link', async () => {
    visit('?from=runs&runs=q%3Dfix');
    serve('completed');
    const { unmount } = renderWithProviders(<RunPage />);
    await userEvent.click(tab(/Changes/));
    expect(query().get('tab')).toBe('changes');
    expect(query().get('runs')).toBe('q=fix');
    unmount();
    renderWithProviders(<RunPage />);
    expect(open()).toBe('Changes 1');
  });

  it('moves between the tabs with the arrow keys', async () => {
    serve('completed');
    renderWithProviders(<RunPage />);
    tab(/Result/).focus();
    await userEvent.keyboard('{ArrowRight}');
    expect(open()).toBe('Activity 2');
    expect(tab(/Activity/)).toHaveFocus();
  });

  it('has no Changes without edits, also when a link asks for it', () => {
    visit('?tab=changes');
    serve('completed', [
      { type: 'agent', id: 'a', timestamp: '', elements: [{ kind: 'text', content: 'Hi.' }] },
    ]);
    renderWithProviders(<RunPage />);
    expect(screen.queryByRole('tab', { name: /Changes/ })).toBeNull();
    expect(open()).toBe('Result');
  });

  it('leads from the result to the problems and to a file, and Back leads out again', async () => {
    serve('completed');
    renderWithProviders(<RunPage />);
    const box = (name: string) => within(screen.getByRole('region', { name }));
    expect(box('Problems on the way').getByText('Commands that failed')).toBeInTheDocument();
    await userEvent.click(box('Problems on the way').getByRole('button', { name: /See them/ }));
    expect(open()).toBe('Activity 2');
    expect(screen.getByRole('button', { name: /Problems/ })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    // jsdom goes back at a later tick, and says so with a popstate that Next listens to.
    await act(async () => {
      const back = new Promise((done) => window.addEventListener('popstate', done, { once: true }));
      window.history.back();
      await back;
      nav.listeners.forEach((listener) => listener());
    });
    expect(open()).toBe('Result');
    await userEvent.click(box('Changed').getByRole('button', { name: 'a.go' }));
    expect(open()).toBe('Changes 1');
    expect(query().get('file')).toBe('x/a.go');
  });

  it('says how far a run is on its way to work, until the agent does something', () => {
    const at = () => screen.getAllByRole('listitem', { current: 'step' }).map((e) => e.textContent);
    const filters = () => screen.queryByRole('searchbox', { name: 'Find in this run' });
    serve('pending', TURNS.slice(0, 1));
    const { rerender } = renderWithProviders(<RunPage />);
    expect(at()).toEqual(['Waiting for a place']);
    // There is nothing to filter yet.
    expect(filters()).toBeNull();
    serve('starting', TURNS.slice(0, 1));
    rerender(<RunPage />);
    expect(at()).toEqual(['Starting the run']);
    expect(screen.getByText('Got a place')).toBeInTheDocument();
    serve('active', TURNS.slice(0, 1));
    rerender(<RunPage />);
    expect(at()).toEqual(['Coder is getting to work']);
    serve('active');
    rerender(<RunPage />);
    expect(screen.queryByRole('list', { name: 'Start of the run' })).toBeNull();
    expect(filters()).toBeInTheDocument();
  });

  it('shows no way to work for a run that ended before it did anything', () => {
    visit('?tab=activity');
    serve('terminated', []);
    renderWithProviders(<RunPage />);
    expect(screen.queryByRole('list', { name: 'Start of the run' })).toBeNull();
    expect(screen.getByText('Nothing has happened yet.')).toBeInTheDocument();
  });

  it('says under each tab that the messages and events of a run were deleted', async () => {
    serve('completed', []);
    Object.assign(ctx.value.run as object, {
      record_deleted_at: '2026-12-20T12:00:00Z',
      record_kept_days: 30,
    });
    renderWithProviders(<RunPage />);
    for (const name of ['Result', 'Activity']) {
      await userEvent.click(screen.getByRole('tab', { name }));
      expect(screen.getByRole('tabpanel')).toHaveTextContent(
        'The messages and events of this run were deletedDeleted on Dec 20, 2026, when this install kept them for 30 days after the end of a run.',
      );
      expect(screen.getByRole('tabpanel')).not.toHaveTextContent(
        /without a last message|Nothing has happened|is in Activity/,
      );
    }
  });

  it('says why a run failed over its last words', () => {
    serve('failed', [
      ...TURNS,
      { type: 'error', id: 'err', timestamp: '', code: 'x', message: 'The sandbox was lost.' },
    ]);
    renderWithProviders(<RunPage />);
    const panel = screen.getByRole('tabpanel');
    expect(panel).toHaveTextContent('The sandbox was lost.');
    expect(panel).toHaveTextContent('The last thing Coder said');
    expect(screen.getByRole('button', { name: 'Run again' })).toBeInTheDocument();
  });
});
