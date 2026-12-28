import { useSyncExternalStore } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { setViewportWidth } from '@keelgate/test-utils/viewport';
import type { Factory, FactoryActivity, Trigger } from '@keelgate/shared/api';

const nav = vi.hoisted(() => ({ push: vi.fn(), listeners: new Set<() => void>() }));
// Next passes a change by the history API on to useSearchParams.
vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: nav.push, replace: vi.fn(), refresh: vi.fn() }),
  usePathname: () => window.location.pathname,
  useSearchParams: () =>
    new URLSearchParams(
      useSyncExternalStore(
        (listen) => {
          nav.listeners.add(listen);
          return () => nav.listeners.delete(listen);
        },
        () => window.location.search,
      ),
    ),
}));

// A server action, which reads the server's settings when it is imported.
vi.mock('../../../policy/_actions/grants', () => ({ searchUsersAction: vi.fn() }));

import { announceAgentCreated } from '../../../agents/_lib/agent-created';
import { FactoryPage } from './factory-page';
import {
  ALERT_DESK,
  BROKEN,
  DESK,
  DESK_ACTIVITY,
  DESK_AGENTS,
  DESK_INSIGHTS,
  DESK_RUN_STATS,
  DESK_TRIGGERS,
  DESK_WITHOUT_FLOW,
  NO_ACTIVITY,
  PLAIN_ACTIVITY,
  SOURCES,
  GENERAL,
  SUPPORT,
  DESK_ENVIRONMENTS,
  agentOf,
  triggerOf,
  withBudget,
  PROPOSALS,
} from '../factories-mock-data';

function serve(
  factory: Factory,
  activity: FactoryActivity = DESK_ACTIVITY(),
  triggers: Trigger[] = DESK_TRIGGERS,
) {
  server.use(
    http.get('/api/agents/factories/:id', () => HttpResponse.json(factory)),
    http.get('/api/agents/factories/:id/activity', () => HttpResponse.json(activity)),
    http.get('/api/agents/types', () => HttpResponse.json({ data: DESK_AGENTS })),
    http.get('/api/agents/types/:id', ({ params }) =>
      HttpResponse.json({ data: withBudget(DESK_AGENTS.find((a) => a.id === params['id'])!) }),
    ),
    http.get('/api/agents/environments', () => HttpResponse.json({ data: DESK_ENVIRONMENTS })),
    http.get('/api/trigger-sources', () => HttpResponse.json({ data: SOURCES })),
    http.get('/api/triggers', () => HttpResponse.json({ data: { triggers, stats: null } })),
    http.get('/api/agents/insights', () => HttpResponse.json(DESK_INSIGHTS)),
    http.get('/api/agents/runs/stats', () => HttpResponse.json({ data: DESK_RUN_STATS })),
  );
}

function open(factory: Factory, query = '', scopes?: string[]) {
  window.history.replaceState(null, '', `/factories/${factory.id}${query}`);
  return renderWithProviders(<FactoryPage id={factory.id} />, scopes && { scopes });
}

const query = () => new URLSearchParams(window.location.search);
const node = (name: RegExp) => screen.findByRole('button', { name });

describe('FactoryPage', () => {
  beforeEach(() => {
    document.body.removeAttribute('style');
    nav.push.mockClear();
    setViewportWidth(1440);
    // jsdom has no layout, and the diagram is drawn for the width it gets.
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(1160);
    for (const name of ['pushState', 'replaceState'] as const) {
      const original = window.history[name].bind(window.history);
      vi.spyOn(window.history, name).mockImplementation((...args) => {
        original(...args);
        nav.listeners.forEach((listen) => listen());
      });
    }
  });
  afterEach(() => vi.restoreAllMocks());

  it('draws the flow with the tickets where they are, and says the same as text', async () => {
    serve(DESK);
    open(DESK);
    expect(
      await node(
        /^Build check: checks\. Build verifier and Risk reviewer\. at work on PR #168, PR #164\. then QA, back to Build \(fails, twice at most\)/,
      ),
    ).toBeInTheDocument();
    expect(await node(/^New issue: trigger\. from GitHub\. turned off/)).toBeInTheDocument();
    const text = within(screen.getByRole('region', { name: 'The flow as text' }));
    expect(text.getAllByRole('listitem')).toHaveLength(15);
    expect(screen.getByText('$41.20 in 7 days')).toBeInTheDocument();
    expect(screen.getByText('4 tickets in work')).toBeInTheDocument();
  });

  it('says where each ticket is and never more than the runs show', async () => {
    serve(DESK);
    open(DESK, '?tab=tickets');
    const row = async (title: string) =>
      (await screen.findByRole('link', { name: title })).closest('[role="row"]')!.textContent;
    expect(await row('Say which address a parcel goes to')).toContain('Build waits for a reply1h');
    expect(await row('Sort the orders by price')).toContain('Build check4m');
    // The last run ended. Whether the result was accepted or merged is not known.
    expect(await row('Show the price with tax')).toContain('Last at Review, ended1h ago');
    expect(await row('The search finds nothing with an accent')).toContain('Last at Spec, failed');
    // Which of its steps the agent worked at is not known, so the agent is named.
    expect(await row('Explain the delivery times')).toContain('Last at Product owner, ended');
    expect(screen.getByText(/Some tickets have others, which are hidden/)).toBeInTheDocument();
    // The table of the other tabs, which writes no title in capitals.
    const heads = screen.getAllByRole('columnheader');
    expect(heads.map((h) => h.textContent)).toEqual([
      'Ticket',
      'Title',
      'Is at',
      'Since',
      'Cost',
      '',
    ]);
    expect(heads[0]!.closest('.uppercase')).toBeNull();
    expect(document.querySelector('th')).toBeNull();
  });

  it('holds the tab, the step and the followed ticket in the address', async () => {
    serve(DESK);
    // The address of the tab that Repository holds now.
    open(DESK, '?tab=parts');
    expect(await screen.findByRole('tab', { name: 'Repository' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
    expect(screen.getByRole('heading', { name: 'What it brings' })).toBeInTheDocument();
    await userEvent.click(screen.getByRole('tab', { name: 'Flow' }));
    expect(query().get('tab')).toBeNull();

    await userEvent.click(await node(/^Build check:/));
    expect(query().get('step')).toBe('build-check');
    const panel = within(screen.getByRole('dialog', { name: 'Build check' }));
    expect(panel.getByRole('group', { name: 'Starts when' })).toHaveTextContent(
      'A pull request gets the label stage:build-checkdesk-build-checkFired 50m agodesk-build-check-riskFired 50m ago',
    );
    expect(panel.getByRole('link', { name: 'desk-build-check' })).toHaveAttribute(
      'href',
      '/triggers?trigger=tr-desk-build-check',
    );
    expect(panel.getByRole('group', { name: 'Last 7 days' })).toHaveTextContent(
      'Last 7 days: 41 runs, 11 sent back, half under 45m, $12.60 spent',
    );
    await userEvent.click(panel.getByRole('link', { name: 'back to Build' }));
    expect(query().get('step')).toBe('build');

    await userEvent.keyboard('{Escape}');
    await userEvent.click(screen.getByRole('button', { name: /^Follow PR .168 in the diagram/ }));
    expect(query().get('ticket')).toBe('ticket-168');
    expect(
      screen.getByText(/went through Spec, Spec check, Spec review, Build, Build check, Build/),
    ).toBeInTheDocument();
    expect(document.querySelectorAll('[data-way]')).toHaveLength(5);
    await userEvent.click(screen.getByRole('button', { name: /PR #168.*Stop following/ }));
    expect(query().get('ticket')).toBeNull();
  });

  it('keeps the words of the steps readable that a followed ticket did not come to', async () => {
    serve(DESK);
    open(DESK, '?ticket=ticket-168');
    const aside = await node(/^QA: checks/);
    const spec = await node(/^Spec: works/);
    // It loses its colour. Less opacity would take the contrast of its words too.
    await waitFor(() => expect(aside.style.background).toBe('var(--color-surface)'));
    expect(aside.style.opacity).toBe('');
    expect(spec.style.background).not.toBe('var(--color-surface)');
  });

  it('fades the side of the diagram that goes on beyond the frame', async () => {
    vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockReturnValue(1400);
    serve(DESK);
    open(DESK);
    const frame = await screen.findByRole('group', { name: 'Diagram of the flow' });
    expect(frame.style.maskImage).toMatch(
      /^linear-gradient\(to right, black, black .*transparent\)$/,
    );
    frame.scrollLeft = 1400 - frame.clientWidth;
    fireEvent.scroll(frame);
    expect(frame.style.maskImage).toMatch(/^linear-gradient\(to right, transparent, .*black\)$/);
  });

  it('opens a chosen step in a modal, and moves nothing in the diagram', async () => {
    serve(DESK);
    open(DESK);
    const review = await node(/^Review: decides/);
    const places = () =>
      [...document.querySelectorAll<HTMLElement>('[data-node]')].map((n) =>
        ['left', 'top', 'width', 'height'].map((side) => n.style.getPropertyValue(side)).join(),
      );
    const before = places();
    await userEvent.click(review);
    const modal = screen.getByRole('dialog', { name: 'Review' });
    expect(places()).toEqual(before);
    await userEvent.click(within(modal).getByRole('button', { name: /close/i }));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(query().get('step')).toBeNull();
    expect(places()).toEqual(before);
  });

  it('says in the modal what is at work, which start is off and what follows', async () => {
    serve(DESK);
    open(DESK, '?step=build');
    const modal = within(await screen.findByRole('dialog', { name: 'Build' }));
    expect(modal.getByText('Works')).toBeInTheDocument();
    const work = await modal.findByRole('group', { name: 'In work here' });
    expect(work).toHaveTextContent(
      /PR .170Say which address a parcel goes towaits for a reply, 1h/,
    );
    // What waits for a person stands still beside what is at work.
    expect(work.querySelectorAll('.animate-pulse')).toHaveLength(1);
    await waitFor(() =>
      expect(modal.getByRole('group', { name: 'Starts when' })).toHaveTextContent(
        'An issue is openeddesk-newNever fired',
      ),
    );
    await waitFor(() =>
      expect(modal.getByRole('group', { name: 'Agent' })).toHaveTextContent(
        'BuilderStart runModelclaude-sonnet-5-6, high effortRuns inDesk devSkillsdesk-core, desk-buildRuns at once1Limits$10.00 a run, $100.00 a monthMay usegithub: issues:write, pulls:write, contents:write (limited to shop)',
      ),
    );
    await userEvent.click(modal.getByRole('link', { name: 'Build check' }));
    expect(query().get('step')).toBe('build-check');

    // Two agents are folded to their names and models.
    const two = within(await screen.findByRole('dialog', { name: 'Build check' }));
    const agents = two.getByRole('group', { name: 'Agents' });
    expect(agents).toHaveTextContent(
      'Build verifierclaude-sonnet-5-6, high effortStart runRisk reviewerclaude-sonnet-5-6, high effortStart run',
    );
    await userEvent.click(two.getByRole('button', { name: 'Details of Risk reviewer' }));
    await waitFor(() => expect(agents).toHaveTextContent('Limits$10.00 a run'));
  });

  it('turns a trigger off, starts an agent and opens the deliveries from the panel of a step', async () => {
    const run = { ...DESK_AGENTS.find((a) => a.slug === 'builder')!, can_run: true };
    let on = true;
    const asked = vi.fn();
    const listed = vi.fn();
    serve(DESK);
    server.use(
      http.get('/api/agents/types', () =>
        HttpResponse.json({ data: DESK_AGENTS.map((a) => (a.id === run.id ? run : a)) }),
      ),
      http.get('/api/triggers', () =>
        HttpResponse.json({
          data: {
            triggers: DESK_TRIGGERS.map((t) =>
              t.name === 'desk-build' ? { ...t, enabled: on, can_switch: true, imported: true } : t,
            ),
            stats: null,
          },
        }),
      ),
      http.patch('/api/triggers/:id', async ({ params, request }) => {
        asked(params['id'], await request.json());
        on = false;
        return HttpResponse.json({ data: { ...DESK_TRIGGERS[0], enabled: false } });
      }),
      http.get('/api/trigger-deliveries', ({ request }) => {
        listed(new URL(request.url).searchParams.getAll('trigger_id'));
        return HttpResponse.json({ data: { deliveries: [], next_cursor: null } });
      }),
    );
    open(DESK, '?step=build', ['agents:types:read', 'triggers:read']);
    const modal = within(await screen.findByRole('dialog', { name: 'Build' }));
    expect(await modal.findByRole('link', { name: 'Start a run of Builder' })).toHaveAttribute(
      'href',
      '/chat?agent=builder',
    );
    // Of the four triggers this person may switch one.
    await userEvent.click(await modal.findByRole('switch', { name: 'Disable desk-build' }));
    expect(modal.getAllByRole('switch')).toHaveLength(1);
    expect(asked).toHaveBeenCalledWith('tr-desk-build', { enabled: false });
    expect(await modal.findByRole('switch', { name: 'Enable desk-build' })).not.toBeChecked();

    await userEvent.click(modal.getByRole('button', { name: 'Last deliveries' }));
    expect(await screen.findByLabelText('Filter deliveries by step')).toHaveValue('build');
    expect(query().get('tab')).toBe('deliveries');
    expect(listed).toHaveBeenLastCalledWith([
      'tr-desk-build',
      'tr-desk-build-again',
      'tr-desk-assigned',
      'tr-desk-new',
    ]);
  });

  it('says why a trigger was not turned off', async () => {
    serve(DESK);
    server.use(
      http.get('/api/agents/types', () =>
        HttpResponse.json({ data: DESK_AGENTS.map((a) => ({ ...a, can_run: true })) }),
      ),
      http.patch('/api/triggers/:id', () =>
        HttpResponse.json({ message: 'not now' }, { status: 503 }),
      ),
    );
    open(DESK, '?step=build');
    const modal = within(await screen.findByRole('dialog', { name: 'Build' }));
    const toggle = await modal.findByRole('switch', { name: 'Disable desk-build' });
    await userEvent.click(toggle);
    expect(await modal.findByRole('alert')).toHaveTextContent(/not now/);
    expect(toggle).toBeChecked();
  });

  it('moves only where an agent is at work', async () => {
    serve(DESK);
    open(DESK);
    const check = await node(/^Build check:/);
    await waitFor(() => expect(check.querySelector('[data-at-work]')).not.toBeNull());
    expect(check.querySelector('.animate-pulse')).not.toBeNull();
    expect((await node(/^QA:/)).querySelector('[data-at-work], .animate-pulse')).toBeNull();
    // PR #168 and PR #164 came from Build. PR #170 waits for a reply, so its line is still.
    const lines = [...document.querySelectorAll('[data-moving]')];
    expect(lines.map((l) => l.getAttribute('data-moving'))).toEqual(['build>build-check']);
  });

  it('shows the logo of the platform that a trigger comes from', async () => {
    serve(DESK);
    open(DESK);
    const icon = (n: HTMLElement) => n.querySelector('[data-origin]')?.getAttribute('data-origin');
    expect(icon(await node(/^Assigned: trigger\. from GitHub/))).toBe('github');
    expect(icon(await node(/^Every hour: trigger\. from Schedule/))).toBe('clock');
    expect(icon(await node(/^Build: works/))).toBeUndefined();
  });

  it('draws the diagram when the sources of the triggers cannot be read', async () => {
    serve(DESK);
    server.use(http.get('/api/trigger-sources', () => new HttpResponse(null, { status: 503 })));
    open(DESK);
    expect((await node(/^Assigned: trigger/)).querySelector('[data-origin]')).toBeNull();
  });

  it('leads the keyboard through the steps, opens one and closes it with Escape', async () => {
    serve(DESK);
    open(DESK);
    const build = await node(/^Build: works/);
    build.focus();
    await userEvent.keyboard('{ArrowRight}');
    const check = await node(/^Build check:/);
    expect(check).toHaveFocus();
    await userEvent.keyboard('{ArrowRight}{ArrowLeft}{Enter}');
    expect(check).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByRole('dialog', { name: 'Build check' })).toBeInTheDocument();
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('dialog', { name: 'Build check' })).not.toBeInTheDocument();
    expect(check).toHaveFocus();
    await userEvent.keyboard('{ArrowUp}');
    expect(await node(/^Spec check:/)).toHaveFocus();
  });

  it('zooms in steps and fits again', async () => {
    serve(DESK);
    open(DESK);
    const zoom = within(await screen.findByRole('group', { name: 'Zoom' }));
    const start = zoom.getByRole('status').textContent;
    await userEvent.click(zoom.getByRole('button', { name: 'Zoom out' }));
    expect(zoom.getByRole('status').textContent).not.toBe(start);
    await userEvent.click(zoom.getByRole('button', { name: 'Fit' }));
    expect(zoom.getByRole('status')).toHaveTextContent(start!);
  });

  it('is a list of steps on a phone, and opens a step in a sheet', async () => {
    setViewportWidth(360);
    serve(DESK);
    open(DESK);
    await userEvent.click(await node(/^Build check:/));
    const sheet = within(await screen.findByRole('dialog', { name: 'Build check' }));
    expect(sheet.getByText('Two agents run the change', { exact: false })).toBeInTheDocument();
    // The sheet has its own entry in the history, so the address leaves the step out.
    expect(query().get('step')).toBeNull();
    expect(screen.queryByRole('group', { name: 'Diagram of the flow' })).not.toBeInTheDocument();
  });

  it('goes from the sheet of a step to its deliveries, and stays there', async () => {
    setViewportWidth(360);
    serve(DESK);
    server.use(
      http.get('/api/trigger-deliveries', () =>
        HttpResponse.json({ data: { deliveries: [], next_cursor: null } }),
      ),
    );
    open(DESK);
    await userEvent.click(await node(/^Build:/));
    const sheet = within(await screen.findByRole('dialog', { name: 'Build' }));
    await userEvent.click(await sheet.findByRole('button', { name: 'Last deliveries' }));
    expect(await screen.findByLabelText('Filter deliveries by step')).toHaveValue('build');
    // The sheet had an entry of its own in the history, which it must not go back over now.
    await act(() => new Promise((settled) => setTimeout(settled, 100)));
    expect(query().get('tab')).toBe('deliveries');
  });

  it('draws a factory without a flow from its triggers and handovers', async () => {
    serve(DESK_WITHOUT_FLOW, PLAIN_ACTIVITY());
    open(DESK_WITHOUT_FLOW);
    expect(await node(/^Build verifier: works\. .*then QA, back to Builder$/)).toBeInTheDocument();
    expect(screen.getByText(/Drawn from the triggers and from the runs/)).toBeInTheDocument();
  });

  it('syncs now, and says why when it cannot', async () => {
    serve(DESK);
    let asked = 0;
    server.use(
      http.post('/api/agents/repository-imports/:id/apply', () => {
        asked++;
        return HttpResponse.json(
          { code: 'conflict', message: 'The import changed meanwhile. Look at it again.' },
          { status: 409 },
        );
      }),
    );
    open(DESK);
    await userEvent.click(await screen.findByRole('button', { name: 'Sync now' }));
    expect(await screen.findByText(/changed meanwhile/)).toBeInTheDocument();
    expect(asked).toBe(1);
  });

  it('lists the changes that wait for a merge', async () => {
    const waiting: Factory = { ...DESK, proposals: PROPOSALS };
    serve(waiting);
    open(waiting);
    await userEvent.click(await screen.findByRole('tab', { name: /^Repository\s*2/ }));
    const list = within(await screen.findByRole('region', { name: 'Proposed changes' }));
    expect(list.getByRole('link', { name: '#58 Let the Builder think longer' })).toHaveAttribute(
      'href',
      PROPOSALS[0]!.url,
    );
    expect(list.getAllByRole('listitem')[1]).toHaveTextContent(
      'The trigger desk-heartbeat, by Maya Chen, 3h ago',
    );
  });

  it('turns the automatic sync off, and disconnects the repository', async () => {
    serve(DESK);
    let connected = true;
    const asked: string[] = [];
    server.use(
      http.patch('/api/agents/repository-imports/:id', async ({ request }) => {
        asked.push(JSON.stringify(await request.json()));
        return HttpResponse.json({ ...DESK.import, follow: false });
      }),
      http.delete('/api/agents/repository-imports/:id', () => {
        asked.push('delete');
        connected = false;
        return new HttpResponse(null, { status: 204 });
      }),
    );
    server.use(
      http.get('/api/agents/factories/:id', () =>
        HttpResponse.json({
          ...DESK,
          import: connected ? { ...DESK.import, follow: asked.length === 0 } : undefined,
        }),
      ),
    );
    open(DESK, '?tab=repository');
    const toggle = await screen.findByRole('switch', {
      name: 'Sync example-org/issue-desk automatically',
    });
    await userEvent.click(toggle);
    await waitFor(() => expect(toggle).not.toBeChecked());
    await userEvent.click(screen.getByRole('button', { name: 'Disconnect' }));
    const dialog = within(await screen.findByRole('dialog'));
    expect(dialog.getByText(/2 environments, 8 agents, 14 triggers from/)).toBeInTheDocument();
    await userEvent.click(dialog.getByRole('button', { name: 'Disconnect' }));
    // The factory stays, with the flow it had and without a repository.
    await waitFor(() =>
      expect(screen.getByRole('tab', { name: 'Flow' })).toHaveAttribute('aria-selected', 'true'),
    );
    expect(await node(/^Build check: checks/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Sync now' })).not.toBeInTheDocument();
    expect(nav.push).not.toHaveBeenCalled();
    expect(asked).toEqual(['{"follow":false}', 'delete']);
  });

  it('shows a factory of the console without anything about a repository to who does not manage it', async () => {
    const seen: Factory = { ...SUPPORT, rights: ['read', 'run'] };
    serve(
      seen,
      { ...NO_ACTIVITY(SUPPORT), handovers: [{ from: 'helper', to: 'writer', runs: 4 }] },
      [
        triggerOf('question', 'helper', { source: 'api' }),
        triggerOf('any-comment', ['helper', 'builder'], { source: 'api' }),
      ],
    );
    server.use(
      http.get('/api/agents/types', () =>
        HttpResponse.json({ data: [agentOf('helper', 'Helper'), agentOf('writer', 'Writer')] }),
      ),
    );
    // The address of a tab that this person does not have.
    open(seen, '?tab=repository');
    expect(await screen.findByRole('tab', { name: 'Flow' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
    expect(await node(/^Helper: works.*then Writer/)).toBeInTheDocument();
    expect(screen.getByText('Ready')).toBeInTheDocument();
    expect(screen.queryByText(/synced/)).not.toBeInTheDocument();
    expect(screen.queryByRole('tab', { name: 'Repository' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Sync now' })).not.toBeInTheDocument();
    expect(screen.queryByText(/keelgate.yml/)).not.toBeInTheDocument();
  });

  it('changes the name of a factory of the console, and deletes it', async () => {
    serve(SUPPORT, NO_ACTIVITY(SUPPORT), []);
    const asked: string[] = [];
    let reads = 0;
    server.use(
      http.get('/api/agents/factories/:id', () => {
        reads += 1;
        // The read after the save never answers, so the page stands on the answer to the save.
        return asked.length > 0 ? new Promise<never>(() => {}) : HttpResponse.json(SUPPORT);
      }),
      http.patch('/api/agents/factories/:id', async ({ request }) => {
        asked.push(await request.text());
        const { rights: _, ...answer } = SUPPORT;
        return HttpResponse.json({ ...answer, name: 'Help desk' });
      }),
      http.delete('/api/agents/factories/:id', ({ request }) => {
        asked.push(new URL(request.url).search);
        return new HttpResponse(null, { status: 204 });
      }),
    );
    open(SUPPORT);
    await userEvent.click(await screen.findByRole('button', { name: 'More actions for Support' }));
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Edit' }));
    const name = await screen.findByLabelText(/^Name/);
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
    await userEvent.clear(name);
    await userEvent.type(name, 'Help desk');
    const before = reads;
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    // The answer says nothing of the rights, and they stay.
    await userEvent.click(
      await screen.findByRole('button', { name: 'More actions for Help desk' }),
    );
    expect(reads).toBeGreaterThan(before);
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Delete' }));
    expect(
      await screen.findByText(/Its 2 agents and 2 triggers go to General and work on as before/),
    ).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Delete factory' }));
    await waitFor(() => expect(nav.push).toHaveBeenCalledWith('/factories'));
    expect(JSON.parse(asked[0]!)).toEqual({ name: 'Help desk', description: SUPPORT.description });
    expect(asked[1]).toBe('?agents=general');
  });

  it('offers neither for General, nor a new agent or trigger for a repository', async () => {
    serve(GENERAL, NO_ACTIVITY(GENERAL), []);
    const { unmount } = open(GENERAL, '?tab=triggers');
    expect(await screen.findByRole('button', { name: 'New trigger' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /^More actions/ })).not.toBeInTheDocument();
    unmount();
    serve(DESK);
    open(DESK, '?tab=agents');
    expect(await screen.findByText('Spend in the last 7 days')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'New agent' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'More actions for Issue desk' })).toBeNull();
    await userEvent.click(screen.getByRole('tab', { name: /^Triggers/ }));
    await screen.findByText('desk-assigned');
    expect(screen.queryByRole('button', { name: 'New trigger' })).not.toBeInTheDocument();
  });

  it('opens the builder for an agent of this factory, and shows it once it is made', async () => {
    const empty = { ...SUPPORT, agents: [], triggers: [] };
    serve(empty, NO_ACTIVITY(empty), []);
    open(empty, '?tab=agents');
    await userEvent.click(await screen.findByRole('button', { name: 'New agent' }));
    expect(query().get('agent')).toBe('new');
    expect(query().get('factory')).toBe(SUPPORT.id);
    serve(SUPPORT, NO_ACTIVITY(SUPPORT), []);
    server.use(
      http.get('/api/agents/types', () =>
        HttpResponse.json({ data: [agentOf('helper', 'Helper'), agentOf('writer', 'Writer')] }),
      ),
    );
    act(() => announceAgentCreated());
    expect(await screen.findByRole('row', { name: 'Open Helper' })).toBeInTheDocument();
  });

  it('moves an agent, and names the triggers that would then cross factories', async () => {
    const both = triggerOf('any-comment', ['helper', 'writer'], { source: 'api' });
    serve(SUPPORT, NO_ACTIVITY(SUPPORT), [
      triggerOf('question', 'helper', { source: 'api' }),
      both,
    ]);
    const moved = vi.fn();
    server.use(
      http.get('/api/agents/types', () =>
        HttpResponse.json({
          data: [
            { ...agentOf('helper', 'Helper'), source: 'api', can_edit: true },
            { ...agentOf('writer', 'Writer'), source: 'api', can_edit: true },
          ],
        }),
      ),
      http.get('/api/agents/factories', () =>
        HttpResponse.json({
          factories: [DESK, SUPPORT, { ...SUPPORT, id: 'f-2', name: 'Docs', agents: [] }],
        }),
      ),
      http.patch('/api/agents/types/:id', async ({ request, params }) => {
        moved(params['id'], await request.json());
        return HttpResponse.json({ data: agentOf('helper', 'Helper') });
      }),
    );
    open(SUPPORT, '?tab=agents');
    await userEvent.click(await screen.findByRole('button', { name: 'More actions for Helper' }));
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Move to a factory' }));
    const dialog = within(await screen.findByRole('dialog'));
    expect(await dialog.findByText('It is in Support now.')).toBeInTheDocument();
    const choice = dialog.getByRole('combobox');
    expect(
      within(choice)
        .getAllByRole<HTMLOptionElement>('option')
        .map((o) => [o.textContent, o.disabled]),
    ).toEqual([
      ['Choose a factory', false],
      ['General', false],
      ['Docs', false],
      ['Issue desk (from a repository)', true],
    ]);
    await userEvent.selectOptions(choice, 'Docs');
    expect(
      await dialog.findByText(/^any-comment would then start agents of two factories/),
    ).toBeInTheDocument();
    await userEvent.click(dialog.getByRole('button', { name: 'Move agent' }));
    await waitFor(() => expect(moved).toHaveBeenCalledWith('at-helper', { factory_id: 'f-2' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
  });

  it('says which parts were not applied, and replaces one once the person agrees', async () => {
    serve(ALERT_DESK, NO_ACTIVITY(ALERT_DESK));
    let sent: unknown;
    server.use(
      http.post('/api/agents/repository-imports/:id/apply', async ({ request }) => {
        sent = await request.json();
        return HttpResponse.json({
          ...ALERT_DESK.import,
          items: ALERT_DESK.import!.items.filter((i) => !i.replaceable),
        });
      }),
    );
    open(ALERT_DESK);
    expect(await screen.findByText('2 parts were not applied.')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'See why' }));
    expect(screen.getByText(/^Needs rights that Sam Lee does not have/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: /^Replace the item/ }));
    const dialog = within(await screen.findByRole('dialog'));
    expect(dialog.getByText(/agent reporter become those of example-org/)).toBeInTheDocument();
    await userEvent.click(dialog.getByRole('button', { name: 'Replace' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(sent).toEqual({ take_over: ['agents/reporter'] });
  });

  it('shows what is wrong with the file, one problem a line', async () => {
    serve(BROKEN);
    open(BROKEN);
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('step "check" names the agent "tester"');
    expect(alert).toHaveTextContent('Everything it brought before stays as it is.');
    expect(alert).not.toHaveTextContent('cannot be imported');
    expect(screen.getByText('Not synced')).toBeInTheDocument();
  });

  it('pauses by turning off the triggers that are on', async () => {
    serve(DESK);
    const sent: string[] = [];
    server.use(
      http.patch('/api/triggers/:id', async ({ params, request }) => {
        const id = String(params['id']);
        sent.push(`${id} ${JSON.stringify(await request.json())}`);
        if (id === 'tr-desk-qa')
          return HttpResponse.json({ message: 'not yours to change' }, { status: 403 });
        return HttpResponse.json({ data: DESK_TRIGGERS.find((t) => t.id === id) });
      }),
    );
    open(DESK);
    await userEvent.click(await screen.findByRole('button', { name: 'Pause' }));
    const dialog = within(await screen.findByRole('dialog'));
    expect(dialog.queryByText('desk-new')).not.toBeInTheDocument();
    await userEvent.click(dialog.getByRole('button', { name: 'Turn off 13 triggers' }));
    // One stays on, so the dialog stays too and says which.
    expect(await dialog.findByRole('alert')).toHaveTextContent(/^desk-qa: /);
    expect(dialog.getByRole('button', { name: 'Turn off 1 trigger' })).toBeInTheDocument();
    expect(sent).toHaveLength(13);
    expect(sent).toContain('tr-desk-build {"enabled":false}');
    expect(sent.some((s) => s.startsWith('tr-desk-new'))).toBe(false);
  });

  it('turns on what a person chooses, without those that never fired', async () => {
    serve(
      DESK,
      DESK_ACTIVITY(),
      DESK_TRIGGERS.map((t) => ({ ...t, enabled: false })),
    );
    const sent: string[] = [];
    server.use(
      http.patch('/api/triggers/:id', ({ params }) => {
        sent.push(String(params['id']));
        return HttpResponse.json({ data: DESK_TRIGGERS[0] });
      }),
    );
    open(DESK);
    expect(await screen.findByText('Turned off')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Turn on' }));
    const dialog = within(await screen.findByRole('dialog'));
    expect(dialog.getByRole('checkbox', { name: /^desk-new/ })).not.toBeChecked();
    await userEvent.click(dialog.getByRole('checkbox', { name: /^desk-comment/ }));
    await userEvent.click(dialog.getByRole('button', { name: 'Turn on 12 triggers' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(sent).toHaveLength(12);
    expect(sent).not.toContain('tr-desk-new');
    expect(sent).not.toContain('tr-desk-comment');
  });

  it('lists its agents with what they cost and run, and no agent of others', async () => {
    serve(DESK);
    server.use(
      http.get('/api/agents/types', () =>
        HttpResponse.json({ data: [...DESK_AGENTS, agentOf('stranger', 'Stranger')] }),
      ),
    );
    open(DESK, '?tab=agents');
    const row = async (name: string) =>
      (await screen.findByRole('row', { name: new RegExp(`Open ${name}|^${name}`) })).textContent;
    await screen.findByText('$13.90');
    expect(await row('Builder')).toMatch(/builder.*Healthy.*2\$13\.90/);
    expect(screen.getByRole('tab', { name: 'Agents8' })).toBeInTheDocument();
    expect(screen.queryByText('Stranger')).not.toBeInTheDocument();
    // Every agent here is of this factory, so no row says it.
    expect(screen.queryByText('Issue desk', { selector: 'a' })).not.toBeInTheDocument();
  });

  it('says how many of its agents are not shared with the viewer', async () => {
    serve(DESK);
    server.use(
      http.get('/api/agents/types', () => HttpResponse.json({ data: DESK_AGENTS.slice(0, 7) })),
    );
    open(DESK, '?tab=agents');
    expect(await screen.findByText('One more agent is not shared with you.')).toBeInTheDocument();
  });

  it('reads its agents and triggers again when one came from elsewhere', async () => {
    const alone = { ...SUPPORT, agents: SUPPORT.agents.slice(0, 1), triggers: [] };
    let now: Factory = alone;
    serve(alone, NO_ACTIVITY(alone), []);
    server.use(
      http.get('/api/agents/factories/:id', () => HttpResponse.json(now)),
      http.get('/api/agents/types', () =>
        HttpResponse.json({
          data: now.agents.map((a) => agentOf(a.name, a.name === 'helper' ? 'Helper' : 'Writer')),
        }),
      ),
    );
    open(alone, '?tab=agents');
    expect(await screen.findByRole('row', { name: 'Open Helper' })).toBeInTheDocument();
    now = SUPPORT;
    act(() => void document.dispatchEvent(new Event('visibilitychange')));
    expect(await screen.findByRole('row', { name: 'Open Writer' })).toBeInTheDocument();
    expect(screen.queryByText(/not shared with you/)).not.toBeInTheDocument();
  });

  it('shows no people to who may write every agent and gives nobody access', async () => {
    serve(SUPPORT, NO_ACTIVITY(SUPPORT), []);
    open(SUPPORT, '', ['agents:types:read', 'agents:types:write', 'triggers:read']);
    expect(await screen.findByRole('tab', { name: 'Limits' })).toBeInTheDocument();
    expect(screen.queryByRole('tab', { name: 'People' })).not.toBeInTheDocument();
  });

  it('lets go of a trigger that starts none of its agents any more, and says so', async () => {
    const question = triggerOf('question', 'helper', { source: 'api', imported: false });
    let stored = question;
    serve(SUPPORT, NO_ACTIVITY(SUPPORT), []);
    server.use(
      http.get('/api/agents/types', () =>
        HttpResponse.json({
          data: [agentOf('helper', 'Helper'), agentOf('stranger', 'Stranger')],
        }),
      ),
      http.get('/api/triggers', () =>
        HttpResponse.json({ data: { triggers: [stored], stats: null } }),
      ),
      http.get('/api/triggers/routing/candidates', () => HttpResponse.json({ data: [] })),
      http.get('/api/models', () => HttpResponse.json({ data: [] })),
      http.get('/api/agents/factories', () => HttpResponse.json({ factories: [SUPPORT] })),
      http.get('/api/trigger-deliveries', () =>
        HttpResponse.json({ data: { deliveries: [], next_cursor: null } }),
      ),
      http.patch('/api/triggers/:id', async ({ request }) => {
        const { agent_type_id } = (await request.json()) as { agent_type_id: string };
        stored = { ...question, agent_type_id, agent_slug: 'stranger' };
        return HttpResponse.json({ data: stored });
      }),
    );
    open(SUPPORT, '?tab=triggers');
    await userEvent.click(await screen.findByRole('row', { name: 'Open question' }));
    const dialog = within(await screen.findByRole('dialog'));
    await userEvent.click(dialog.getByRole('tab', { name: 'Configuration' }));
    await userEvent.click(dialog.getByRole('button', { name: /^Target/ }));
    await userEvent.click(await dialog.findByRole('radio', { name: /Stranger/ }));
    await userEvent.click(dialog.getByRole('button', { name: 'Save target' }));
    expect(
      await screen.findByText(
        'question starts no agent of Support any more, so it is not listed here.',
      ),
    ).toBeInTheDocument();
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('saves where a trigger of the factory sends its message', async () => {
    const note = triggerOf('note', '', {
      source: 'api',
      imported: false,
      target_kind: 'message',
      message: { channel: 'slack', integration: 'team-slack', slack_channel: 'C0OLD0001' },
    });
    const factory = { ...SUPPORT, triggers: [{ id: note.id, name: note.name }] };
    const sent = vi.fn();
    serve(factory, NO_ACTIVITY(factory), [note]);
    server.use(
      http.get('/api/trigger-deliveries', () =>
        HttpResponse.json({ data: { deliveries: [], next_cursor: null } }),
      ),
      http.patch('/api/triggers/:id', async ({ request }) => {
        sent(await request.json());
        return HttpResponse.json({ data: note });
      }),
    );
    open(factory, '?tab=triggers');
    await userEvent.click(await screen.findByRole('row', { name: 'Open note' }));
    const dialog = within(await screen.findByRole('dialog'));
    await userEvent.click(dialog.getByRole('tab', { name: 'Configuration' }));
    await userEvent.click(dialog.getByRole('button', { name: /^Target/ }));
    const channel = await dialog.findByDisplayValue('C0OLD0001');
    await userEvent.clear(channel);
    await userEvent.type(channel, 'C0NEW0001');
    await userEvent.click(dialog.getByRole('button', { name: 'Save target' }));
    await waitFor(() =>
      expect(sent).toHaveBeenCalledWith({
        message: { channel: 'slack', integration: 'team-slack', slack_channel: 'C0NEW0001' },
      }),
    );
    expect(dialog.queryByText('Editing is not available here.')).not.toBeInTheDocument();
  });

  it('lists its own triggers, turns one off, and shows that in the diagram', async () => {
    const stranger = triggerOf('stranger', 'builder');
    let triggers = [...DESK_TRIGGERS, stranger];
    serve(DESK);
    server.use(
      http.get('/api/triggers', () => HttpResponse.json({ data: { triggers, stats: null } })),
      http.patch('/api/triggers/:id', async ({ params, request }) => {
        const body = (await request.json()) as { enabled: boolean };
        triggers = triggers.map((t) => (t.id === params.id ? { ...t, ...body } : t));
        return HttpResponse.json({ data: triggers.find((t) => t.id === params.id) });
      }),
    );
    open(DESK, '?tab=triggers');
    const heartbeat = await screen.findByRole('switch', { name: /desk-heartbeat/ });
    expect(screen.queryByText('stranger')).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'New trigger' })).not.toBeInTheDocument();
    await userEvent.click(heartbeat);
    await waitFor(() =>
      expect(screen.getByRole('switch', { name: /desk-heartbeat/ })).not.toBeChecked(),
    );
    await userEvent.click(screen.getByRole('tab', { name: 'Flow' }));
    expect(await node(/^Every hour: trigger\..*turned off/)).toBeInTheDocument();
  });

  it('says that triggers are not shared with who may not see them', async () => {
    serve(DESK);
    open(DESK, '?tab=triggers', ['agents:types:read']);
    expect(await screen.findByText('You may not see triggers')).toBeInTheDocument();
  });

  it('shows the triggers of the factory to who may see this one alone, and no people', async () => {
    const seen: Factory = { ...SUPPORT, rights: ['read'] };
    serve(seen, NO_ACTIVITY(seen), [triggerOf('question', 'helper', { source: 'api' })]);
    open(seen, '?tab=people', [
      `factories:${SUPPORT.id}:read`,
      'agents:types:helper:read',
      'triggers:agents:helper:read',
    ]);
    expect(await screen.findByRole('tab', { name: 'Flow' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
    expect(screen.queryByRole('tab', { name: 'People' })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('tab', { name: /^Triggers/ }));
    expect(await screen.findByText('question')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'New trigger' })).toBeDisabled();
  });

  it('lets a builder make agents and switch triggers, and not manage the factory', async () => {
    const built: Factory = {
      ...SUPPORT,
      rights: ['read', 'run', 'triggers:switch', 'agents:delegated:write'],
    };
    serve(built, NO_ACTIVITY(built), [
      triggerOf('question', 'helper', { source: 'api', can_switch: true }),
    ]);
    const switched = vi.fn();
    server.use(
      http.get('/api/agents/types', () =>
        HttpResponse.json({ data: [agentOf('helper', 'Helper'), agentOf('writer', 'Writer')] }),
      ),
      http.patch('/api/triggers/:id', async ({ request }) => {
        switched(await request.json());
        return HttpResponse.json({ data: triggerOf('question', 'helper') });
      }),
    );
    open(built, '?tab=agents', [
      `factories:${built.id}:agents:delegated:write`,
      'triggers:agents:helper:read',
    ]);
    expect(await screen.findByRole('button', { name: 'New agent' })).toBeEnabled();
    expect(screen.getByRole('button', { name: 'Pause' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'More actions for Support' })).toBeNull();
    expect(screen.queryByRole('tab', { name: 'People' })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('tab', { name: /^Triggers/ }));
    await userEvent.click(await screen.findByRole('switch', { name: 'Disable question' }));
    await waitFor(() => expect(switched).toHaveBeenCalledWith({ enabled: false }));
    expect(screen.getByRole('button', { name: 'New trigger' })).toBeDisabled();
  });

  it('lets a manager do everything in it, and choose only among the sources there are', async () => {
    serve(SUPPORT, NO_ACTIVITY(SUPPORT), []);
    open(SUPPORT, '?tab=triggers', [
      `factories:${SUPPORT.id}:manage`,
      'triggers:agents:helper:write',
      'triggers:agents:helper:read',
    ]);
    expect(await screen.findByRole('tab', { name: 'People' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'More actions for Support' })).toBeInTheDocument();
    await userEvent.click(await screen.findByRole('button', { name: 'New trigger' }));
    await userEvent.click(await screen.findByRole('radio', { name: /^Webhook/ }));
    expect(await screen.findByRole('radio', { name: /^github/ })).toBeInTheDocument();
    expect(screen.queryByRole('radio', { name: /^New source/ })).not.toBeInTheDocument();
  });

  it('offers no change to who may only read, and draws the flow without the triggers', async () => {
    serve({ ...DESK, rights: ['read'] }, { ...NO_ACTIVITY(DESK), others_hidden: true });
    server.use(http.get('/api/triggers', () => HttpResponse.json({}, { status: 403 })));
    open(DESK, '?step=build', ['agents:types:read']);
    const panel = within(await screen.findByRole('dialog', { name: 'Build' }));
    expect(panel.getByText('You may not see what these wait for')).toBeInTheDocument();
    expect(panel.getByText(/Others are hidden/)).toBeInTheDocument();
    for (const name of ['Sync now', 'Pause', 'Turn on']) {
      expect(screen.queryByRole('button', { name })).not.toBeInTheDocument();
    }
  });

  it('says that a factory is gone, and that one did not load', async () => {
    serve(DESK);
    server.use(
      http.get('/api/agents/factories/:id', () =>
        HttpResponse.json({ message: 'import not found' }, { status: 404 }),
      ),
    );
    const view = open(DESK);
    expect(await screen.findByText('Factory not found')).toBeInTheDocument();
    view.unmount();

    server.use(http.get('/api/agents/factories/:id', () => HttpResponse.json({}, { status: 503 })));
    open(DESK);
    expect(await screen.findByText('The factory did not load')).toBeInTheDocument();
    serve(DESK);
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByRole('heading', { name: 'Issue desk' })).toBeInTheDocument();
  });

  it('keeps the flow when what it did cannot be read', async () => {
    serve(DESK);
    server.use(
      http.get('/api/agents/factories/:id/activity', () =>
        HttpResponse.json({ message: 'failed to read' }, { status: 500 }),
      ),
    );
    open(DESK);
    expect(await node(/^Build check:/)).toBeInTheDocument();
    expect(await screen.findByText(/What the agents did could not be read/)).toBeInTheDocument();
  });
});
