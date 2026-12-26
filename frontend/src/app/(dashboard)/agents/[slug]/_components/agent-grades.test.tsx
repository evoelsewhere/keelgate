import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import { VIEWPORT, setViewportWidth } from '@keelgate/test-utils/viewport';

vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: vi.fn(), replace: vi.fn(), refresh: vi.fn() }),
  usePathname: () => '/agents/code-reviewer',
  useSearchParams: () => new URLSearchParams(),
}));

import { GradersList } from './grader-list';
import { GraderPage } from './grader-page';
import { graderFleet } from './agent-grades-mock-data';

const fleet = graderFleet();

describe('GradersList', () => {
  beforeEach(() => setViewportWidth(VIEWPORT.desktop));
  afterEach(() => vi.restoreAllMocks());

  it('shows each status as the API reads it', () => {
    renderWithProviders(<GradersList graders={fleet.list} onOpen={vi.fn()} />);
    const failing = fleet.list.filter((g) => g.status === 'failing').length;
    expect(
      screen.getByRole('heading', {
        level: 2,
        name: `${failing} of ${fleet.list.length} graders failing`,
      }),
    ).toBeInTheDocument();
    expect(screen.getByText('Last 30 graded runs of each')).toBeInTheDocument();
    expect(screen.getByRole('columnheader', { name: 'Runs' })).toBeInTheDocument();
    // security-flags has a minimum and under 15 graded runs.
    const few = screen.getByText('security-flags').closest('[role="row"]') as HTMLElement;
    expect(within(few).getByText('Not enough runs')).toBeInTheDocument();
    // tone has no minimum, so its rate has no "needs".
    const tone = screen.getByText('tone').closest('[role="row"]') as HTMLElement;
    expect(within(tone).getByText(/% passed$/)).toBeInTheDocument();
    expect(within(tone).queryByText(/needs/)).toBeNull();
  });

  it('adds the too large count to the graded runs', () => {
    const [first, ...rest] = fleet.list;
    renderWithProviders(
      <GradersList graders={[{ ...first!, too_large: 1 }, ...rest]} onOpen={vi.fn()} />,
    );
    const row = screen.getByText(first!.name).closest('[role="row"]') as HTMLElement;
    expect(within(row).getByText(`${first!.graded}, 1 too large`)).toBeInTheDocument();
  });

  it('filters to failing Graders', async () => {
    renderWithProviders(<GradersList graders={fleet.list} onOpen={vi.fn()} />);
    await userEvent.click(screen.getByRole('button', { name: /^Failing/ }));
    expect(screen.getByText('reads-callers')).toBeInTheDocument();
    expect(screen.queryByText('tone')).toBeNull();
  });

  it('leaves the status colour to the icon, not to the rate', () => {
    renderWithProviders(<GradersList graders={fleet.list} onOpen={vi.fn()} />);
    for (const rate of screen.getAllByText(/% passed/))
      expect(rate.className).not.toMatch(/status-/);
  });

  it('keeps the focus and the search when a filter is chosen', async () => {
    renderWithProviders(<GradersList graders={fleet.list} onOpen={vi.fn()} />);
    const search = screen.getByRole('textbox', { name: /Search graders/ });
    await userEvent.type(search, 'read');
    const failing = screen.getByRole('button', { name: /^Failing/ });
    await userEvent.click(failing);
    expect(failing).toHaveFocus();
    expect(screen.getByRole('textbox', { name: /Search graders/ })).toHaveValue('read');
  });

  it('opens a Grader by name', async () => {
    const onOpen = vi.fn();
    renderWithProviders(<GradersList graders={fleet.list} onOpen={onOpen} />);
    await userEvent.click(screen.getByText('no-push'));
    expect(onOpen).toHaveBeenCalledWith('no-push');
  });

  it('shows the empty state without Graders', () => {
    renderWithProviders(<GradersList graders={[]} onOpen={vi.fn()} />);
    expect(screen.getByText('No graders')).toBeInTheDocument();
  });
});

describe('GradersList on a phone', () => {
  beforeEach(() => setViewportWidth(VIEWPORT.phone));
  afterEach(() => vi.restoreAllMocks());

  it('stacks the name, rate and graded runs in one cell, with no columns to scroll to', () => {
    const [first, ...rest] = fleet.list;
    renderWithProviders(
      <GradersList graders={[{ ...first!, too_large: 1 }, ...rest]} onOpen={vi.fn()} />,
    );
    const row = screen.getByText(first!.name).closest('[role="row"]') as HTMLElement;
    expect(within(row).getAllByRole('cell')).toHaveLength(1);
    expect(within(row).getByText(/% passed/)).toBeInTheDocument();
    expect(within(row).getByText(`${first!.graded} graded, 1 too large`)).toBeInTheDocument();
  });

  it('keeps the status filter after the search, in the table toolbar', async () => {
    const { container } = renderWithProviders(
      <GradersList graders={fleet.list} onOpen={vi.fn()} />,
    );
    const filter = screen.getByRole('button', { name: /^Failing/ });
    expect(container.querySelector('[data-slot="data-table-filters"]')).toContainElement(filter);
    await userEvent.click(filter);
    expect(screen.queryByText('tone')).toBeNull();
  });
});

describe('GraderPage', () => {
  it('lists questions with counts and links their failed runs to the Runs tab', () => {
    const grader = fleet.detail['summary-accurate']!;
    renderWithProviders(<GraderPage grader={grader} slug="code-reviewer" onBack={vi.fn()} />);
    expect(screen.getByText('17 of the last 30 runs passed', { exact: false })).toBeInTheDocument();
    expect(screen.getByText(/needs 80%/)).toBeInTheDocument();
    expect(screen.getByText('What it asks')).toBeInTheDocument();
    const link = screen.getAllByRole('link', { name: /All failed runs for this question/ })[0];
    expect(link).toHaveAttribute(
      'href',
      '/agents/code-reviewer?tab=runs&grader=summary-accurate&question=summary-correct&verdict=fail',
    );
  });

  it('lists a single question with its runs after it', () => {
    const grader = fleet.detail['ci-read']!;
    renderWithProviders(<GraderPage grader={grader} slug="code-reviewer" onBack={vi.fn()} />);
    expect(screen.queryByText('Verdicts')).toBeNull();
    expect(screen.getByText('Failed or uncertain runs (1)')).toBeInTheDocument();
  });

  it('counts runs too large to grade and says when a question has no failed or uncertain runs', async () => {
    const base = fleet.detail['summary-accurate']!;
    const quiet = { ...base.questions[0]!, failed: 0, uncertain: 0, runs: [] };
    const grader = { ...base, too_large: 2, questions: [base.questions[1]!, quiet] };
    renderWithProviders(<GraderPage grader={grader} slug="code-reviewer" onBack={vi.fn()} />);
    expect(screen.getByText(/, 2 too large to grade/)).toBeInTheDocument();
    await userEvent.click(screen.getByText(quiet.question));
    expect(screen.getByText('No failed or uncertain runs')).toBeInTheDocument();
  });

  it('writes the needed share of a failing grader in the ordinary ink', () => {
    renderWithProviders(
      <GraderPage
        grader={fleet.detail['summary-accurate']!}
        slug="code-reviewer"
        onBack={vi.fn()}
      />,
    );
    expect(screen.getByText(/needs 80%/).className).not.toMatch(/status-/);
  });

  it('reads "not enough runs" under the minimum count', () => {
    renderWithProviders(
      <GraderPage
        grader={{ ...fleet.detail['ci-read']!, status: 'not_enough_runs', passed: 5, graded: 5 }}
        slug="code-reviewer"
        onBack={vi.fn()}
      />,
    );
    expect(screen.getByText('Not enough runs')).toBeInTheDocument();
    expect(screen.queryByText(/, not enough runs/)).toBeNull();
  });

  it('labels each question with its type, and an open question lists its answers with counts', async () => {
    const grader = fleet.detail['summary-accurate']!;
    renderWithProviders(<GraderPage grader={grader} slug="code-reviewer" onBack={vi.fn()} />);
    expect(screen.getAllByText('Yes/No, passes on Yes')).toHaveLength(2);
    // summary-correct is open first: Yes passes on 25 runs, No on 5.
    const table = screen
      .getByText('Runs (last 30)')
      .closest('[role="table"], [role="grid"]') as HTMLElement;
    const yes = within(table).getByText('Yes').closest('[role="row"]') as HTMLElement;
    expect(within(yes).getByLabelText('Passes')).toBeInTheDocument();
    expect(within(yes).getByText('25')).toBeInTheDocument();
    const no = within(table).getByText('No').closest('[role="row"]') as HTMLElement;
    expect(within(no).queryByLabelText('Passes')).toBeNull();
    expect(within(no).getByText('5')).toBeInTheDocument();

    await userEvent.click(screen.getByText('How long is the summary?'));
    const skip = screen.getByText('There is no summary').closest('[role="row"]') as HTMLElement;
    expect(within(skip).getByText(', skips the question', { exact: false })).toBeInTheDocument();
    expect(within(skip).queryByLabelText('Passes')).toBeNull();
    expect(within(skip).getByText('0')).toBeInTheDocument();
  });

  it('lists the answers of a single question', () => {
    renderWithProviders(
      <GraderPage grader={fleet.detail['ci-read']!} slug="code-reviewer" onBack={vi.fn()} />,
    );
    const yes = screen.getByText('Yes').closest('[role="row"]') as HTMLElement;
    expect(within(yes).getByText('29')).toBeInTheDocument();
    expect(screen.getByText('Runs (last 30)')).toBeInTheDocument();
  });

  it('shows the spec as facts, and each question line', () => {
    renderWithProviders(
      <GraderPage
        grader={fleet.detail['summary-accurate']!}
        slug="code-reviewer"
        onBack={vi.fn()}
      />,
    );
    expect(screen.queryByRole('button', { name: 'View spec' })).toBeNull();
    const facts = screen.getAllByRole('term').map((term) => term.textContent);
    expect(facts).toEqual(['Applies when', 'Threshold', 'Model', 'Version']);
    expect(screen.getByText('pass 0.7, fail 0.3')).toBeInTheDocument();
    expect(screen.getByText('typesafe/jev-1-14')).toBeInTheDocument();
    expect(
      screen.getByText(
        'Scale, passes on “One or two sentences”, “Three or four sentences”, skips on “There is no summary”',
      ),
    ).toBeInTheDocument();
    expect(
      screen.getByText('Yes/No, passes on Yes, threshold pass 0.9, fail 0.1'),
    ).toBeInTheDocument();
  });

  it('leaves Applies when out of the facts when it is unset', () => {
    renderWithProviders(
      <GraderPage grader={fleet.detail['ci-read']!} slug="code-reviewer" onBack={vi.fn()} />,
    );
    expect(screen.getAllByRole('term').map((term) => term.textContent)).toEqual([
      'Threshold',
      'Model',
      'Version',
    ]);
    expect(screen.getByRole('button', { name: 'All graders' })).toBeInTheDocument();
  });

  it('shows the pass rate by configuration, marks few runs and says it is no controlled comparison', () => {
    setViewportWidth(VIEWPORT.desktop);
    renderWithProviders(
      <GraderPage
        grader={fleet.detail['summary-accurate']!}
        slug="code-reviewer"
        onBack={vi.fn()}
      />,
    );
    expect(screen.getByText('Pass rate by configuration')).toBeInTheDocument();
    const few = screen.getByText('9f41c27').closest('[role="row"]') as HTMLElement;
    expect(within(few).getByText('2 of 3')).toBeInTheDocument();
    expect(within(few).getByText(/67%/)).toHaveTextContent('67%, few runs');
    const many = screen.getByText('c58a661').closest('[role="row"]') as HTMLElement;
    expect(within(many).getByText('61 of 84')).toBeInTheDocument();
    expect(within(many).queryByText(/few runs/)).toBeNull();
    expect(screen.getByText(/not a controlled comparison/)).toBeInTheDocument();
  });

  it('leaves the configurations out when none has graded runs', () => {
    renderWithProviders(
      <GraderPage grader={fleet.detail['ci-read']!} slug="code-reviewer" onBack={vi.fn()} />,
    );
    expect(screen.queryByText('Pass rate by configuration')).toBeNull();
    expect(screen.queryByText(/not a controlled comparison/)).toBeNull();
  });

  it('stacks a configuration in one cell on a phone', () => {
    setViewportWidth(VIEWPORT.phone);
    renderWithProviders(
      <GraderPage
        grader={fleet.detail['summary-accurate']!}
        slug="code-reviewer"
        onBack={vi.fn()}
      />,
    );
    const row = screen.getByText('9f41c27').closest('[role="row"]') as HTMLElement;
    expect(within(row).getAllByRole('cell')).toHaveLength(1);
    expect(within(row).getByText(/2 of 3 passed, first run/)).toBeInTheDocument();
    setViewportWidth(VIEWPORT.desktop);
  });

  it('stacks a run in one cell on a phone, so its title is not squeezed', () => {
    setViewportWidth(VIEWPORT.phone);
    const grader = fleet.detail['ci-read']!;
    const run = grader.questions[0]!.runs[0]!;
    renderWithProviders(<GraderPage grader={grader} slug="code-reviewer" onBack={vi.fn()} />);
    const row = screen.getByText(run.title ?? run.run_id).closest('[role="row"]') as HTMLElement;
    expect(within(row).getAllByRole('cell')).toHaveLength(1);
    setViewportWidth(VIEWPORT.desktop);
  });

  it('shows five runs and then all of them', async () => {
    const base = fleet.detail['summary-accurate']!;
    const runs = Array.from({ length: 7 }, (_, i) => ({
      run_id: `run-${i}`,
      title: `Run ${i}`,
      started_at: '2026-11-18T00:00:00Z',
      verdict: 'fail' as const,
    }));
    const grader = {
      ...base,
      questions: [{ ...base.questions[0]!, failed: 7, uncertain: 0, runs }],
    };
    renderWithProviders(<GraderPage grader={grader} slug="code-reviewer" onBack={vi.fn()} />);
    expect(screen.queryByText('Run 5')).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: 'Show all 7' }));
    expect(screen.getByText('Run 6')).toBeInTheDocument();
  });
});
