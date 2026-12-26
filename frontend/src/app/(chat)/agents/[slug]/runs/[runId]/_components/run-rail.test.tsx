import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { RunView } from '../_lib/run-view';
import type { ChainRun } from '../_lib/chain-runs';
import { renderWithProviders as render } from '@keelgate/test-utils';
import { imageParts, RunRail } from './run-rail';

vi.mock('../_context/run-context', () => ({
  useRunContext: () => ({ agentType: null, runState: null }),
}));
vi.mock('../_hooks/use-run-grades', () => ({ useRunGrades: () => null }));
const search = vi.hoisted(() => ({ params: new URLSearchParams() }));
vi.mock('next/navigation', () => ({ useSearchParams: () => search.params }));

const run = {
  id: 'run-1',
  agent: { name: 'Code Reviewer', slug: 'code-reviewer' },
  model: '',
  harness: '',
  entries: [],
  spend: { usd: 0, limitUsd: null },
  sources: [
    {
      kind: 'issue',
      url: 'https://plane.example.com/issues/355/',
      label: 'CON-355',
      origin: 'inherited',
      from_run: 'run-a',
    },
  ],
} as unknown as RunView;

const chainRun = (i: number, current = false): ChainRun => ({
  id: current ? 'run-1' : `run-${String.fromCharCode(97 + i)}`,
  slug: 'factory',
  label: current ? 'Code Reviewer' : `Factory ${i}`,
  meta: `08:0${i}`,
  running: false,
  failed: i === 2,
  outcome: { words: 'Completed', tone: 'good', cut: false },
  spanMs: 60_000,
  current,
  cost: '$0.10',
});

describe('RunRail chain', () => {
  beforeEach(() => {
    search.params = new URLSearchParams();
  });

  it('names the run an inherited link came from and links to it', () => {
    render(<RunRail run={run} chain={[chainRun(0), chainRun(1, true)]} />);
    expect(screen.getAllByRole('link', { name: 'Factory 0, started 08:00' })[0]).toHaveAttribute(
      'href',
      '/agents/factory/runs/run-a',
    );
    expect(screen.getByText(/Linked from/)).toBeInTheDocument();
  });

  it('keeps the Runs page filters on the link to that run', () => {
    search.params = new URLSearchParams('from=runs&runs=q%3Dbuild');
    render(<RunRail run={run} chain={[chainRun(0), chainRun(1, true)]} />);
    expect(screen.getByRole('link', { name: 'Factory 0, started 08:00' })).toHaveAttribute(
      'href',
      '/agents/factory/runs/run-a?from=runs&runs=q%3Dbuild',
    );
  });

  it('leaves the runs of the chain to the pane, and an inherited link names no run page', () => {
    render(<RunRail run={run} />);
    expect(screen.queryByText('Linked runs')).toBeNull();
    expect(screen.getAllByRole('link').map((a) => a.textContent)).toEqual(['CON-355']);
  });
});

const record: NonNullable<RunView['record']> = {
  requests: 247,
  inputTokens: 100,
  outputTokens: 50,
  cachedTokens: 4_900,
  cacheReadTokens: 4_900,
  connectors: [],
  bundles: [],
  skillsUnavailable: false,
};
const IMAGE = `ghcr.io/example-org/keelgate-sandbox-go:${'3f2a9c1e0b'.repeat(4)}`;
const row = (name: RegExp) => screen.getByRole('button', { name });

describe('RunRail set-up', () => {
  it('says what effort the run started with, once the model is opened', async () => {
    const on = { ...run, harness: 'claude-code', model: 'anthropic/claude-opus-4-7' };
    const { rerender } = render(<RunRail run={{ ...on, effort: 'xhigh' }} chain={[]} />);
    expect(screen.queryByText('Extra high')).toBeNull();
    await userEvent.click(row(/^Model claude-opus-4-7$/));
    expect(screen.getByText('Extra high')).toBeVisible();
    rerender(<RunRail run={on} chain={[]} />);
    expect(screen.getByText("The model's default")).toBeVisible();
  });

  it('cuts a long tag, and has the whole image on focus', async () => {
    expect(imageParts(IMAGE)).toEqual({ name: 'keelgate-sandbox-go', version: '3f2a9c1' });
    expect(imageParts('r.io/a/base@sha256:0a1b2c3d4e5f')).toEqual({
      name: 'base',
      version: '0a1b2c3',
    });
    expect(imageParts('base:1.27').version).toBe('1.27');
    render(
      <RunRail
        run={{ ...run, record: { ...record, sandbox: { image: IMAGE, environment: 'dev' } } }}
      />,
    );
    await userEvent.click(row(/^Environment dev$/));
    await userEvent.tab();
    expect(await screen.findByRole('tooltip')).toHaveTextContent(IMAGE);
  });

  it('counts what the run may change, and opens to every resource', async () => {
    const connectors = [
      { connection: 'github', actions: ['contents:read', 'pulls:read', 'pulls:write'] },
    ];
    render(<RunRail run={{ ...run, record: { ...record, connectors } }} />);
    await userEvent.click(row(/^Access GitHub, writes 1$/));
    expect(screen.getByText('pulls').parentElement).toHaveTextContent('pullsread, write');
    expect(screen.getByText('contents').parentElement).toHaveTextContent('contentsread');
  });

  it('says on the closed line that a skill was not delivered, and why once opened', async () => {
    const skill = { marketplace: 'team', path: 'skills/pdf', name: 'pdf' };
    const bundles = [
      {
        name: 'Office',
        slug: 'office',
        skills: [
          { ...skill, commit: 'abc1234def', invocations: 1 },
          { ...skill, path: 'skills/docx', name: 'docx', commit: null, reason: 'too_large' },
        ],
      },
    ];
    render(<RunRail run={{ ...run, record: { ...record, bundles } }} />);
    const skills = row(/^Skills Not all delivered 1 of 2, used 1$/);
    expect(screen.queryByText('Office')).toBeNull();
    await userEvent.click(skills);
    expect(screen.getByText('Office')).toBeVisible();
    expect(screen.getByText(/size limit/)).toBeVisible();
  });
});

describe('RunRail cost', () => {
  it('shows the limit and how much of the input came from the cache', () => {
    render(<RunRail run={{ ...run, record, spend: { usd: 0.29, limitUsd: 15 } }} />);
    const cost = within(screen.getByRole('region', { name: 'Cost' }));
    expect(cost.getByText('$0.29')).toBeInTheDocument();
    expect(cost.getByText('of $15.00')).toBeInTheDocument();
    expect(cost.getByText('247 model calls, 98% of the input from cache')).toBeInTheDocument();
    expect(cost.getByRole('progressbar')).toBeInTheDocument();
  });

  it('has no bar without a limit', () => {
    render(<RunRail run={{ ...run, record, spend: { usd: 0.29, limitUsd: null } }} />);
    expect(screen.queryByRole('progressbar')).toBeNull();
  });
});
