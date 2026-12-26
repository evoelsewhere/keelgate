import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';

const nav = vi.hoisted(() => ({ push: vi.fn() }));
vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: nav.push, replace: vi.fn(), refresh: vi.fn() }),
  usePathname: () => '/agents',
  useSearchParams: () => new URLSearchParams(),
}));

import { AgentsShell } from './agents-shell';
import { AGENT_ROWS, RUN_ROWS, mockRunArgs } from './agents-mock-data';
import { mockInsightsResponse } from './agents-insights-mock-data';
import { DESK, applied } from '../../factories/_components/factories-mock-data';

const [first, second, ...others] = AGENT_ROWS;
const declared = { declared: true, repository: 'github.com/example-org/issue-desk' };

function renderPage(agents = [{ ...first!, ...declared }, { ...second!, ...declared }, ...others]) {
  return renderWithProviders(
    <AgentsShell
      initialAgentTypes={agents}
      {...mockRunArgs(RUN_ROWS)}
      initialError={null}
      initialInsights={mockInsightsResponse('7d')}
    />,
  );
}

describe('agents that a factory brought', () => {
  beforeEach(() => {
    nav.push.mockClear();
    server.use(
      http.get('/api/agents/types/drafts', () => HttpResponse.json({ data: [] })),
      http.get('/api/agents/repository-imports', () =>
        HttpResponse.json({
          imports: [{ ...DESK, items: [applied('agents', first!.slug, { id: first!.id })] }],
        }),
      ),
    );
  });

  it('lead to their factory, and the others name their repository', async () => {
    renderPage();
    const link = await screen.findByRole('link', { name: 'Factory Issue desk' });
    expect(link).toHaveAttribute('href', `/factories/${DESK.id}`);
    // The row opens the agent. The link in it does not.
    link.addEventListener('click', (event) => event.preventDefault());
    await userEvent.click(link);
    expect(nav.push).not.toHaveBeenCalled();
    expect(screen.getByText(/^Managed (by|in git)/)).toBeInTheDocument();
  });

  it('are imported under Factories, and no longer here', async () => {
    const view = renderPage();
    await screen.findByRole('link', { name: 'Factory Issue desk' });
    expect(screen.queryByRole('button', { name: /Import|Repositories/ })).not.toBeInTheDocument();
    view.unmount();

    renderPage([]);
    const empty = (await screen.findByText('No agents yet')).closest<HTMLElement>('[data-slot]')!;
    expect(within(empty).getByRole('link', { name: 'Factories' })).toHaveAttribute(
      'href',
      '/factories',
    );
  });
});
