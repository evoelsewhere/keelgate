import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import type { Memory } from '@keelgate/shared/api';
import { WaitingProposalsProvider } from '../../_components/waiting-proposals';
import { MemoryList } from './memory-list';
import {
  ADVISED,
  ALL_MEMORIES,
  DISTANCE,
  ENDED,
  IN_USE,
  MANY,
  MERGED,
  OUTSIDE,
  PROPOSED,
  RETIRED,
  OF_RUNS,
  UNDECIDED,
  WAITING_OWNERS,
  WRONG,
  listOf,
  memory,
  waitingOf,
} from './memory-mock-data';

let sent: { id: string; body: unknown }[] = [];
let asked: string[] = [];

/** Serves `memories()` and records each change. `answer` refuses one. */
function serve(
  memories: () => Memory[],
  { canWrite = true, answer }: { canWrite?: boolean; answer?: () => Response } = {},
) {
  server.use(
    http.get('/api/agents/memories', ({ request }) => {
      asked.push(new URL(request.url).search);
      return HttpResponse.json(listOf(memories(), canWrite));
    }),
    http.patch('/api/agents/memories/:id', async ({ request, params }) => {
      const body = (await request.json()) as object;
      sent.push({ id: String(params.id), body });
      const found = memories().find((m) => m.id === params.id);
      return answer?.() ?? HttpResponse.json({ ...found, state: 'active' });
    }),
  );
}

const conflict = () =>
  HttpResponse.json({ code: 'conflict', message: 'the memory changed' }, { status: 409 });

const render = () =>
  renderWithProviders(
    <MemoryList
      owner={{ agent_type_id: 'at-1' }}
      noun="this agent"
      permission="permission to change this agent"
    />,
  );

const press = async (name: RegExp) => {
  await userEvent.click(await screen.findByRole('button', { name }));
};

beforeEach(() => {
  sent = [];
  asked = [];
});

describe('MemoryList', () => {
  it('reads the memories of its owner and groups them', async () => {
    serve(() => ALL_MEMORIES);
    render();
    const proposals = await screen.findByRole('region', { name: 'Proposals' });
    expect(asked).toEqual(['?agent_type_id=at-1']);
    expect(within(proposals).getByText(PROPOSED.text)).toBeInTheDocument();
    expect(within(proposals).getByText(OUTSIDE.text)).toBeInTheDocument();
    expect(
      within(screen.getByRole('region', { name: 'In use' })).getByText('3 of 40 at most'),
    ).toBeInTheDocument();
    expect(
      within(screen.getByRole('region', { name: 'Ended' })).getByText(ENDED.text),
    ).toBeInTheDocument();
    // The retired ones are folded away until somebody asks.
    expect(screen.queryByText(RETIRED[0]!.text)).toBeNull();
    await press(/^Retired and rejected \(2\)/);
    expect(screen.getByText(RETIRED[0]!.text)).toBeInTheDocument();
  });

  it('says which memories no run starts with, also after a save', async () => {
    serve(() => [...MANY, memory({ id: 'mem-late', left_out: true })]);
    render();
    const inUse = within(await screen.findByRole('region', { name: 'In use' }));
    expect(
      inUse.getByText(
        '13 of 40 at most. A run starts with 10 at most, and memories of its repositories take 3 of the places first.',
      ),
    ).toBeInTheDocument();
    expect(inUse.getAllByText('No run starts with it, since others come first')).toHaveLength(3);
    await userEvent.click(inUse.getByRole('button', { name: /^Still true: Route.Length/ }));
    expect(
      await screen.findByText(/^Saved, in use until .* No run of this agent starts with it/),
    ).toBeInTheDocument();
  });

  it('says that no run gets the memories of a repository on another host', async () => {
    server.use(
      http.get('/api/agents/memories', () =>
        HttpResponse.json({ ...listOf([memory()]), reaches_runs: false }),
      ),
    );
    render();
    expect(await screen.findByText(/^No run gets these memories/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Add' })).toBeNull();
    expect(screen.getByRole('button', { name: /^Retire:/ })).toBeInTheDocument();
  });

  it('says how far a source is trusted, and warns of a run from outside', async () => {
    serve(() => [PROPOSED, OUTSIDE]);
    render();
    expect(
      await screen.findByText(/From a run that a member or a schedule started/),
    ).toBeInTheDocument();
    expect(screen.getByText(/From a run that somebody outside started/)).toBeInTheDocument();
    expect(screen.getAllByText('Somebody outside started or joined this run')).toHaveLength(1);
    expect(screen.getByRole('link', { name: 'run 9b1d0e6f' })).toHaveAttribute(
      'href',
      `/agents/code-reviewer/runs/${OUTSIDE.run_id}`,
    );
  });

  it('shows what a run wrote as in use, and why such a memory went by itself', async () => {
    serve(() => OF_RUNS);
    render();
    expect(await screen.findByText(/^Written by code-reviewer/)).not.toHaveTextContent('accepted');
    expect(screen.queryByRole('heading', { name: 'Proposals' })).toBeNull();
    await press(/^Retired and rejected/);
    expect(screen.getByText(/^Retired since runs called it wrong on/)).toBeInTheDocument();
    expect(screen.getByText(/^Retired to make room for a newer one on/)).toBeInTheDocument();
  });

  it('has no button that accepts more than one', async () => {
    serve(() => [PROPOSED, OUTSIDE]);
    render();
    await screen.findByText(PROPOSED.text);
    expect(screen.queryByRole('button', { name: /all/i })).toBeNull();
    expect(screen.getAllByRole('button', { name: /^Accept:/ })).toHaveLength(2);
  });

  it.each([
    [/^Accept:/, PROPOSED, { version: 1, decision: 'accept' }],
    [/^Reject:/, PROPOSED, { version: 1, decision: 'reject' }],
    [/^Still true:/, memory({ version: 4 }), { version: 4, expires_in_days: 90 }],
    // It was given 180 days, and a confirmation takes none of them away.
    [
      /^Still true:/,
      memory({ expires_at: new Date(Date.now() + 177.5 * 86_400_000).toISOString() }),
      { version: 1, expires_in_days: 178 },
    ],
    [/^Retire:/, memory({ version: 4 }), { version: 4, decision: 'retire' }],
  ])('%s sends the version it saw and nothing else', async (name, m, body) => {
    serve(() => [m]);
    render();
    await press(name);
    await waitFor(() => expect(sent).toEqual([{ id: m.id, body }]));
    // The list is read again, and the page says what happened.
    await waitFor(() => expect(asked).toHaveLength(2));
    expect(
      await screen.findByText(/^Saved\. Runs of this agent start with it/),
    ).toBeInTheDocument();
  });

  it('says until when a proposal waits, and offers no Accept once its time is over', async () => {
    serve(() => [{ ...PROPOSED, waits_until: '2027-01-26T10:00:00Z' }, UNDECIDED]);
    render();
    const waits = within(await screen.findByRole('region', { name: 'Proposals' }));
    expect(waits.getByText('Waits until 26 January')).toBeInTheDocument();
    expect(waits.getAllByRole('button')).toHaveLength(3);
    const late = within(screen.getByRole('region', { name: 'Not decided' }));
    expect(late.getByText('Nobody decided within 30 days')).toBeInTheDocument();
    expect(late.getByText(UNDECIDED.text)).toBeInTheDocument();
    expect(late.queryByText(/Waits until/)).toBeNull();
    expect(late.getAllByRole('button').map((b) => b.textContent)).toEqual(['Reject']);
    await userEvent.click(late.getByRole('button', { name: /^Reject:/ }));
    await waitFor(() =>
      expect(sent).toEqual([{ id: UNDECIDED.id, body: { version: 1, decision: 'reject' } }]),
    );
  });

  it('explains a proposal whose time ended while the page was open, and shows it so', async () => {
    let refused = false;
    serve(() => [refused ? { ...PROPOSED, undecided: true } : PROPOSED], {
      answer: () => {
        refused = true;
        return HttpResponse.json(
          {
            code: 'memory_undecided',
            message: 'nobody decided within 30 days, so this proposal can no longer be accepted',
          },
          { status: 409 },
        );
      },
    });
    render();
    await press(/^Accept:/);
    expect(await screen.findByText(/^Nobody decided within 30 days, so/)).toBeInTheDocument();
    expect(screen.queryByText(/Somebody else/)).toBeNull();
    expect(screen.queryByRole('button', { name: /^Accept:/ })).toBeNull();
  });

  it('has what waits counted again after a decision', async () => {
    const counted = vi.fn(() => HttpResponse.json(waitingOf(WAITING_OWNERS)));
    server.use(http.get('/api/agents/memories/waiting', counted));
    serve(() => [PROPOSED]);
    renderWithProviders(
      <WaitingProposalsProvider>
        <MemoryList owner={{ agent_type_id: 'at-1' }} noun="this agent" permission="permission" />
      </WaitingProposalsProvider>,
    );
    await waitFor(() => expect(counted).toHaveBeenCalledTimes(1));
    await press(/^Accept:/);
    await waitFor(() => expect(counted).toHaveBeenCalledTimes(2));
  });

  it('restores a retired one', async () => {
    serve(() => [RETIRED[0]!]);
    render();
    await press(/^Retired and rejected/);
    await press(/^Restore:/);
    await waitFor(() =>
      expect(sent).toEqual([{ id: 'mem-5', body: { version: 1, decision: 'restore' } }]),
    );
  });

  it('edits a proposal and accepts it in one request', async () => {
    serve(() => [PROPOSED]);
    render();
    await press(/^Edit and accept:/);
    const dialog = within(await screen.findByRole('dialog'));
    const text = dialog.getByLabelText('What runs should know');
    await userEvent.clear(text);
    await userEvent.type(text, 'Start the database first.');
    await userEvent.selectOptions(dialog.getByLabelText('Ends'), '30');
    await userEvent.click(dialog.getByRole('button', { name: 'Accept' }));
    await waitFor(() =>
      expect(sent).toEqual([
        {
          id: PROPOSED.id,
          body: {
            version: 1,
            decision: 'accept',
            text: 'Start the database first.',
            expires_in_days: 30,
          },
        },
      ]),
    );
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  });

  it('keeps what was typed when somebody else changed it, and saves over the newer copy', async () => {
    const seen = memory();
    const now = memory({ version: 2, text: 'Theirs' });
    let refused = false;
    serve(() => [refused ? now : seen], {
      answer: () => {
        if (refused) return HttpResponse.json({ ...now, version: 3, text: 'Mine' });
        refused = true;
        return conflict();
      },
    });
    render();
    await press(/^Edit:/);
    const dialog = within(await screen.findByRole('dialog'));
    const text = dialog.getByLabelText('What runs should know');
    await userEvent.clear(text);
    await userEvent.type(text, 'Mine');
    await userEvent.click(dialog.getByRole('button', { name: 'Save changes' }));

    expect(await dialog.findByText(/Somebody else changed this memory/)).toBeInTheDocument();
    expect(dialog.getByText('It says now: “Theirs”')).toBeInTheDocument();
    expect(text).toHaveValue('Mine');

    await userEvent.click(dialog.getByRole('button', { name: 'Save changes' }));
    await waitFor(() =>
      expect(sent.map((s) => s.body)).toEqual([
        { version: 1, text: 'Mine' },
        { version: 2, text: 'Mine' },
      ]),
    );
  });

  it('loads the newer copy when the reader gives up their own', async () => {
    let refused = false;
    serve(() => [refused ? memory({ version: 2, text: 'Theirs' }) : memory()], {
      answer: () => {
        refused = true;
        return conflict();
      },
    });
    render();
    await press(/^Edit:/);
    const dialog = within(await screen.findByRole('dialog'));
    const text = dialog.getByLabelText('What runs should know');
    await userEvent.type(text, ' More.');
    await userEvent.click(dialog.getByRole('button', { name: 'Save changes' }));
    await userEvent.click(
      await dialog.findByRole('button', { name: 'Discard my changes and load it' }),
    );
    expect(text).toHaveValue('Theirs');
    // The button is in the form and must not save it.
    expect(sent).toHaveLength(1);
  });

  it('explains a conflict of a button and shows the memory as it is now', async () => {
    let refused = false;
    serve(() => [refused ? memory({ version: 2, text: 'Theirs' }) : memory()], {
      answer: () => {
        refused = true;
        return conflict();
      },
    });
    render();
    await press(/^Retire:/);
    expect(await screen.findByText(/Somebody else changed this memory/)).toBeInTheDocument();
    expect(screen.getByText('Theirs')).toBeInTheDocument();
  });

  it('says that there is no room, which is a 409 too', async () => {
    serve(() => [PROPOSED], {
      answer: () =>
        HttpResponse.json(
          {
            code: 'memory_limit',
            message: 'too many memories: 40 is the most for one agent or repository',
          },
          { status: 409 },
        ),
    });
    render();
    await press(/^Accept:/);
    expect(
      await screen.findByText('40 is the most for one agent or repository'),
    ).toBeInTheDocument();
    expect(screen.queryByText(/Somebody else/)).toBeNull();
  });

  it('adds one with its reason, sources and end', async () => {
    let added: unknown;
    serve(() => IN_USE);
    server.use(
      http.post('/api/agents/memories', async ({ request }) => {
        added = await request.json();
        return HttpResponse.json(memory({ id: 'mem-new' }), { status: 201 });
      }),
    );
    render();
    await press(/^Add$/);
    const dialog = within(await screen.findByRole('dialog'));
    await userEvent.click(dialog.getByRole('button', { name: 'Add memory' }));
    expect(await dialog.findByText('Required.')).toBeInTheDocument();
    await userEvent.type(dialog.getByLabelText('What runs should know'), 'A note');
    expect(dialog.getByText('6 of 500 characters')).toBeInTheDocument();
    await userEvent.type(dialog.getByLabelText('Why'), 'Seen twice');
    await userEvent.type(dialog.getByLabelText('Sources'), 'a.md{enter}b.md');
    await userEvent.selectOptions(dialog.getByLabelText('Ends'), '180');
    await userEvent.click(dialog.getByRole('button', { name: 'Add memory' }));
    await waitFor(() =>
      expect(added).toEqual({
        agent_type_id: 'at-1',
        text: 'A note',
        reason: 'Seen twice',
        sources: ['a.md', 'b.md'],
        expires_in_days: 180,
      }),
    );
  });

  it('hides every action from a reader', async () => {
    serve(() => ALL_MEMORIES, { canWrite: false });
    render();
    expect(
      await screen.findByText(/To change them you need permission to change this agent/),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /^(Accept|Edit|Reject|Still true|Retire:|Add)/ }),
    ).toBeNull();
  });

  it('shows the reasons of the runs that call it wrong', async () => {
    serve(() => [WRONG]);
    render();
    expect(await screen.findByText('5 runs say that this is wrong')).toBeInTheDocument();
    expect(screen.getByText(`“${WRONG.wrongs[0]}”`)).toBeInTheDocument();
  });

  it('shows the text of a run as plain text and links only http sources', async () => {
    serve(() => [
      memory({
        text: '<img src=x onerror=alert(1)> [a](https://evil.example)\u202e',
        sources: ['javascript:alert(1)', 'https://example.com/a', 'notes.md'],
      }),
    ]);
    render();
    expect(
      await screen.findByText('<img src=x onerror=alert(1)> [a](https://evil.example)<U+202E>'),
    ).toBeInTheDocument();
    const links = screen.getAllByRole('link');
    expect(links.map((l) => l.getAttribute('href'))).toEqual(['https://example.com/a']);
    expect(links[0]).toHaveAttribute('rel', expect.stringContaining('noopener'));
  });

  it('shows what a suggestion of the nightly tidying would retire', async () => {
    serve(() => [MERGED, ...IN_USE, DISTANCE]);
    render();
    const proposals = within(await screen.findByRole('region', { name: 'Proposals' }));
    expect(proposals.getByText('Suggested by the nightly tidying')).toBeInTheDocument();
    expect(proposals.getByText('Retires these 2')).toBeInTheDocument();
    expect(proposals.getByText(IN_USE[0]!.text)).toBeInTheDocument();
    expect(proposals.getByText(DISTANCE.text)).toBeInTheDocument();
    expect(proposals.queryByText(IN_USE[1]!.text)).toBeNull();
  });

  it('says that a memory it was written from is retired since', async () => {
    serve(() => [MERGED, IN_USE[0]!, { ...DISTANCE, state: 'retired' }]);
    render();
    const proposals = within(await screen.findByRole('region', { name: 'Proposals' }));
    expect(proposals.getByText('Written in place of')).toBeInTheDocument();
    expect(proposals.getByText('Retired since')).toBeInTheDocument();
    expect(proposals.getByText(/^It cannot come into use/)).toBeInTheDocument();
  });

  it('says what the restore of a rejected suggestion would retire', async () => {
    serve(() => [{ ...MERGED, state: 'rejected' }, IN_USE[0]!, DISTANCE]);
    render();
    await press(/^Retired and rejected \(1\)/);
    expect(screen.getByText('Restoring it would retire these 2')).toBeInTheDocument();
  });

  it.each([
    [/^Keep:/, { version: 1, expires_in_days: 90 }],
    [/^Retire:/, { version: 1, decision: 'retire' }],
  ])('answers the advice with %s', async (name, body) => {
    serve(() => [ADVISED]);
    render();
    expect(await screen.findByText(ADVISED.advice!)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /^Still true/ })).toBeNull();
    await press(name);
    await waitFor(() => expect(sent).toEqual([{ id: 'mem-7', body }]));
  });

  it('brings a memory back that was retired while its form was open', async () => {
    let refused = false;
    serve(() => [refused ? memory({ state: 'retired' }) : memory()], {
      answer: () => {
        if (refused) return HttpResponse.json(memory({ version: 2 }));
        refused = true;
        return conflict();
      },
    });
    render();
    await press(/^Edit:/);
    const dialog = within(await screen.findByRole('dialog'));
    await userEvent.type(dialog.getByLabelText('What runs should know'), ' More.');
    await userEvent.click(dialog.getByRole('button', { name: 'Save changes' }));
    expect(await dialog.findByText(/a save brings it back/)).toBeInTheDocument();
    await userEvent.click(dialog.getByRole('button', { name: 'Save and restore' }));
    await waitFor(() => expect(sent).toHaveLength(2));
    expect(sent[1]?.body).toMatchObject({ decision: 'restore', version: 1 });
  });

  it('says what a memory is for when there is none', async () => {
    serve(() => []);
    render();
    expect(await screen.findByText('No memories yet')).toBeInTheDocument();
    expect(screen.getByText(/later runs of this agent start with/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Add' })).toBeInTheDocument();
  });

  it('says that they did not load, and reads them again on request', async () => {
    server.use(
      http.get('/api/agents/memories', () =>
        HttpResponse.json({ message: 'not available right now' }, { status: 500 }),
      ),
    );
    render();
    expect(await screen.findByText('Memories did not load')).toBeInTheDocument();
    serve(() => IN_USE);
    await press(/^Try again$/);
    expect(await screen.findByText(IN_USE[0]!.text)).toBeInTheDocument();
  });
});
