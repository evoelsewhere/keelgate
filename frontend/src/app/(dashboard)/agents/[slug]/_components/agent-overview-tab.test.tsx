import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { VIEWPORT, setViewportWidth } from '@keelgate/test-utils/viewport';
import { toAgentTypeRow } from '../../_types';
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

function renderTab(overview: AgentOverview | undefined) {
  renderWithProviders(
    <AgentDetailProvider
      initialAgent={agent}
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
        onAddAccess={() => {}}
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

// The Access card reads this; its own test covers what it shows.
beforeEach(() => {
  server.use(
    http.get('/api/agents/types/:id/effective-access', () => HttpResponse.json({ data: null })),
  );
});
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
  it('shows the rights the agent has through a connection', async () => {
    server.use(
      http.get('/api/agents/types/:id/effective-access', () =>
        HttpResponse.json({
          data: {
            open: false,
            own_hosts: [],
            environments: [],
            environment_hosts: [],
            connector_egress: [],
            connectors: [{ connection: 'github-acme', actions: ['issues:write'] }],
            hosts: [],
          },
        }),
      ),
    );
    renderTab(full());
    expect(await screen.findByText('github-acme')).toBeInTheDocument();
    expect(screen.getByTitle('issues:write')).toBeInTheDocument();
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
