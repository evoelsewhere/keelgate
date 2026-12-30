import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import {
  PROPOSED,
  RUN_MEMORIES,
  UNDECIDED,
  OF_RUNS,
} from '@keelgate/app/(dashboard)/memory/_components/memory-mock-data';
import type { RunConfiguration, RunMemoriesResponse } from '@keelgate/shared/api';

const run = vi.hoisted(() => ({ state: 'completed' as string | null }));
vi.mock('../_context/run-context', () => ({ useRunContext: () => ({ runState: run.state }) }));
const layout = vi.hoisted(() => ({ name: 'wide' }));
vi.mock('../_lib/run-layout', () => ({ useRunLayout: () => layout.name }));

import { RailConfiguration } from './run-configuration';
import { RailMemories } from './run-memories';

const CONFIGURATION: RunConfiguration = {
  digest: 'd2',
  kept: true,
  instructions: 'New',
  model: 'anthropic/claude-sonnet-4-6',
  reasoning_effort: 'high',
  framework: 'claude-code',
  skills: null,
  before: {
    digest: 'd1',
    last_run_at: '2026-12-03T08:00:00Z',
    comparable: true,
    changes: [{ field: 'instructions', before: 'Old', after: 'New' }],
  },
};

const serveConfiguration = (c: RunConfiguration | null) =>
  server.use(
    http.get('/api/agents/runs/run-1/configuration', () =>
      c
        ? HttpResponse.json(c)
        : HttpResponse.json({ code: 'resource_not_found', message: 'none' }, { status: 404 }),
    ),
  );

const serveMemories = (m: RunMemoriesResponse) => {
  const reads = vi.fn();
  server.use(
    http.get('/api/agents/runs/run-1/memories', () => {
      reads();
      return HttpResponse.json(m);
    }),
  );
  return reads;
};

/** Opens a line of the set-up by its name and value. */
const open = async (name: string) => userEvent.click(await screen.findByRole('button', { name }));

beforeEach(() => {
  run.state = 'completed';
  layout.name = 'wide';
});

describe('RailConfiguration', () => {
  it('names what the run started with and what changed since the version before', async () => {
    serveConfiguration(CONFIGURATION);
    renderWithProviders(<RailConfiguration runId="run-1" />);
    await open('Version Instructions');
    expect(
      await screen.findByText('Claude Code, anthropic/claude-sonnet-4-6, High effort'),
    ).toBeInTheDocument();
    expect(screen.getByText(/last used on Dec 3, 2026/)).toBeInTheDocument();
    expect(screen.getByText('Instructions changed')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Show what changed' }));
    const dialog = within(await screen.findByRole('dialog'));
    expect(dialog.getByText('Old')).toBeInTheDocument();
    expect(dialog.getByText('New')).toBeInTheDocument();
  });

  it('opens in place on a phone, where the rail is in a sheet', async () => {
    layout.name = 'phone';
    serveConfiguration(CONFIGURATION);
    renderWithProviders(<RailConfiguration runId="run-1" />);
    await open('Version Instructions');
    await userEvent.click(screen.getByRole('button', { name: 'Show what changed' }));
    expect(screen.getByText('Old')).toBeInTheDocument();
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('says what was not kept', async () => {
    serveConfiguration({
      ...CONFIGURATION,
      kept: false,
      before: { ...CONFIGURATION.before!, comparable: false, changes: [] },
    });
    renderWithProviders(<RailConfiguration runId="run-1" />);
    await open('Version not kept');
    expect(
      await screen.findByText('What this run was started with was not kept.'),
    ).toBeInTheDocument();
    expect(screen.getByText(/is not known/)).toBeInTheDocument();
  });

  it('shows nothing for a 404', async () => {
    let answered = false;
    server.use(
      http.get('/api/agents/runs/run-1/configuration', () => {
        answered = true;
        return HttpResponse.json({ message: 'none' }, { status: 404 });
      }),
    );
    const { container } = renderWithProviders(<RailConfiguration runId="run-1" />);
    await waitFor(() => expect(answered).toBe(true));
    expect(container.textContent).toBe('');
  });
});

describe('RailMemories', () => {
  it('opens the memories as the run got them', async () => {
    serveMemories({
      ...RUN_MEMORIES,
      proposal: { ...PROPOSED, waits_until: '2027-01-26T10:00:00Z' },
    });
    renderWithProviders(<RailMemories runId="run-1" slug="code-reviewer" />);
    await open('Memories 4, 1 helped, 1 wrong');
    expect(screen.getByText('Found 1 memory by searching')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Started with 3 memories' }));
    const dialog = within(await screen.findByRole('dialog'));
    const start = within(dialog.getByRole('region', { name: 'Started with' }));
    expect(start.getByText('Changed since')).toBeInTheDocument();
    expect(start.getByText('Retired since')).toBeInTheDocument();
    expect(start.getByText(/The run said that it helped/)).toBeInTheDocument();
    expect(start.getByText(/The run said that it is wrong/)).toBeInTheDocument();
    expect(start.getByText('The run did not say whether it helped.')).toBeInTheDocument();
    const found = within(dialog.getByRole('region', { name: 'Found by searching' }));
    expect(found.getByText('For example-org/geo-utils')).toBeInTheDocument();
    const proposed = within(dialog.getByRole('region', { name: 'Written by this run' }));
    expect(proposed.getByText('Waits until 26 January')).toBeInTheDocument();
    expect(proposed.getByRole('link', { name: 'Decide on it' })).toHaveAttribute(
      'href',
      '/agents/code-reviewer?tab=memory',
    );
  });

  it('says that what the run wrote is in use, with nothing to decide', async () => {
    serveMemories({ memories: [], proposal: OF_RUNS[0]! });
    renderWithProviders(<RailMemories runId="run-1" slug="code-reviewer" />);
    await open('Memories 1 written');
    await userEvent.click(screen.getByRole('button', { name: 'Wrote a memory' }));
    const dialog = within(await screen.findByRole('dialog'));
    expect(dialog.getByText('In use')).toBeInTheDocument();
    expect(dialog.queryByRole('link', { name: 'Decide on it' })).toBeNull();
  });

  it('says that nobody decided in time on what the run proposed', async () => {
    serveMemories({ memories: [], proposal: UNDECIDED });
    renderWithProviders(<RailMemories runId="run-1" slug="code-reviewer" />);
    await open('Memories 1 written');
    await userEvent.click(screen.getByRole('button', { name: 'Proposed a memory' }));
    const dialog = within(await screen.findByRole('dialog'));
    expect(dialog.getByText('Nobody decided within 30 days')).toBeInTheDocument();
    expect(dialog.getByRole('link', { name: 'Open its list' })).toBeInTheDocument();
    expect(dialog.queryByRole('link', { name: 'Decide on it' })).toBeNull();
  });

  it('shows both versions of a memory that changed while the run worked, and counts it once', async () => {
    const [first] = RUN_MEMORIES.memories;
    serveMemories({
      memories: [
        { ...first!, text: 'Use --old.', changed_since: true, feedback: '', feedback_reason: '' },
        { ...first!, text: 'Use --new.', version: 2, given: 'recall', feedback: 'wrong' },
      ],
      proposal: null,
    });
    renderWithProviders(<RailMemories runId="run-1" slug="code-reviewer" />);
    await open('Memories 1, 1 wrong');
    await userEvent.click(screen.getByRole('button', { name: 'Started with 1 memory' }));
    const dialog = within(await screen.findByRole('dialog'));
    const start = within(dialog.getByRole('region', { name: 'Started with' }));
    expect(start.getByText('Use --old.')).toBeInTheDocument();
    expect(start.getByText('The run did not say whether it helped.')).toBeInTheDocument();
    const found = within(dialog.getByRole('region', { name: 'Found by searching' }));
    expect(found.getByText('Use --new.')).toBeInTheDocument();
    expect(found.getByText(/The run said that it is wrong/)).toBeInTheDocument();
  });

  it('shows nothing when there is none, and reads nothing before the run starts', async () => {
    const reads = serveMemories({ memories: [], proposal: null });
    run.state = 'pending';
    const { container, rerender } = renderWithProviders(
      <RailMemories runId="run-1" slug="code-reviewer" />,
    );
    expect(reads).not.toHaveBeenCalled();
    run.state = 'active';
    rerender(<RailMemories runId="run-1" slug="code-reviewer" />);
    await waitFor(() => expect(reads).toHaveBeenCalledTimes(1));
    expect(container.textContent).toBe('');
    // What the run said while it worked is there once it stops.
    run.state = 'completed';
    rerender(<RailMemories runId="run-1" slug="code-reviewer" />);
    await waitFor(() => expect(reads).toHaveBeenCalledTimes(2));
  });
});
