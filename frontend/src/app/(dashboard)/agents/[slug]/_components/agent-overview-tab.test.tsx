import { afterEach, describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import { VIEWPORT, setViewportWidth } from '@keelgate/test-utils/viewport';
import { toAgentTypeRow } from '../../_types';
import type { AgentTypeRow } from '../../_types';
import { CODE_REVIEWER } from '../../_components/agents-mock-data';
import { toAgentOverview } from '../../_lib/overview';
import type { AgentOverview } from '../../_lib/overview';
import { AgentDetailProvider } from '../_context/agent-detail-context';
import { mockOverview, mockRunStatsOnly } from './agent-overview-mock-data';
import { AgentOverviewTab } from './agent-overview-tab';

vi.mock('next/navigation', async (orig) => ({
  ...(await orig<typeof import('next/navigation')>()),
  useRouter: () => ({ push: vi.fn() }),
}));

const agent = toAgentTypeRow(CODE_REVIEWER);
const full = () => toAgentOverview(mockOverview(agent.slug, '7d'));

function renderTab(
  overview: AgentOverview | undefined,
  { row = agent, onAddAccess = vi.fn() }: { row?: AgentTypeRow; onAddAccess?: () => void } = {},
) {
  renderWithProviders(
    <AgentDetailProvider
      initialAgent={row}
      initialRuns={[]}
      initialNextCursor={null}
      initialStateCounts={null}
      initialError={null}
      initialStatus="success"
    >
      <AgentOverviewTab
        overview={overview}
        status="ready"
        period="7d"
        onPeriodChange={() => {}}
        onEditInstructions={() => {}}
        onAddAccess={onAddAccess}
        onViewAllRuns={() => {}}
        onStartRun={() => {}}
      />
    </AgentDetailProvider>,
  );
}

const strip = () => screen.getByLabelText('Run and usage figures');
const labels = () =>
  [...strip().querySelectorAll('[data-slot="metric"] > :first-child')].map((e) => e.textContent);
const figure = (label: string) =>
  within(strip()).getByText(label).closest('[data-slot="metric"]') as HTMLElement;

afterEach(() => vi.restoreAllMocks());

describe('AgentOverviewTab figures', () => {
  it('shows runs, success, median time, tokens and spend in one strip', () => {
    renderTab(full());
    expect(labels()).toEqual(['Runs', 'Success', 'Median time', 'Tokens', 'Spend']);
    expect(screen.getByText('Last 7 days')).toBeInTheDocument();
  });

  it('leaves out tokens, spend and the spend card without the usage scope', () => {
    renderTab(toAgentOverview(mockRunStatsOnly(agent.slug, '7d')));
    expect(labels()).toEqual(['Runs', 'Success', 'Median time']);
    expect(screen.queryByText('Spend')).toBeNull();
  });

  it('says which figures did not load, and shows the others', () => {
    const overview = full();
    delete overview.usage;
    overview.failed.usage = true;
    renderTab(overview);
    expect(figure('Tokens')).toHaveTextContent('–');
    expect(figure('Tokens')).toHaveTextContent('Did not load');
    expect(figure('Spend')).toHaveTextContent('Did not load');
    expect(figure('Runs')).toHaveTextContent(String(overview.runs!.total));
  });
});

describe('AgentOverviewTab cards', () => {
  it('lists what the agent may access, by what it opens', () => {
    renderTab(full(), {
      row: { ...agent, grantScopes: ['inference:invoke', 'mcp:github:pull_requests.get:use'] },
    });
    expect(screen.getByText('Models')).toBeInTheDocument();
    expect(screen.getByText('MCP tools')).toBeInTheDocument();
    expect(screen.getByTitle('mcp:github:pull_requests.get:use')).toHaveTextContent(
      'mcp:github:pull_requests.get:use',
    );
    expect(screen.queryByText('Other')).toBeNull();
  });

  it('says when the agent has no access, and offers to add it to a person who may', async () => {
    const onAddAccess = vi.fn();
    renderTab(full(), { row: { ...agent, grantScopes: [], canEdit: true }, onAddAccess });
    expect(screen.getByText('This agent has no access yet')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Add access' }));
    expect(onAddAccess).toHaveBeenCalled();
  });

  it('offers no way to add access to a person who may not', () => {
    renderTab(full(), { row: { ...agent, grantScopes: [], canEdit: false } });
    expect(screen.queryByRole('button', { name: 'Add access' })).toBeNull();
  });

  it('keeps the model and identity mode out of the About card', () => {
    renderTab(full());
    expect(screen.getByText('Max concurrent runs')).toBeInTheDocument();
    expect(screen.queryByText(agent.modelId)).toBeNull();
    expect(screen.queryByText('Identity model')).toBeNull();
  });

  it('has no ring of tokens, and no duration card when nothing finished', () => {
    const overview = full();
    overview.runs = { ...overview.runs!, finished: 0 };
    renderTab(overview);
    expect(screen.queryByText('Token usage')).toBeNull();
    expect(screen.queryByText('Run duration')).toBeNull();
  });

  it('puts access before the instructions on a narrow screen', () => {
    setViewportWidth(VIEWPORT.phone);
    renderTab(full());
    const access = screen.getByText('Access');
    const instructions = screen.getByText('Instructions');
    expect(
      access.compareDocumentPosition(instructions) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).not.toBe(0);
  });
});
