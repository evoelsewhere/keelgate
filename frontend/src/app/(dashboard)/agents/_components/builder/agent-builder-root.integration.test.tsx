import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';

// Next's useSearchParams follows the History API; this one does the same.
vi.mock('next/navigation', async () => {
  const { useMemo, useSyncExternalStore } = await import('react');
  const subscribe = (onChange: () => void) => {
    window.addEventListener('test:url', onChange);
    return () => window.removeEventListener('test:url', onChange);
  };
  return {
    useRouter: () => ({ push: vi.fn(), replace: vi.fn(), refresh: vi.fn() }),
    usePathname: () => '/agents',
    useSearchParams: () => {
      const search = useSyncExternalStore(subscribe, () => window.location.search);
      return useMemo(() => new URLSearchParams(search), [search]);
    },
  };
});

import type { FactoryRight } from '@keelgate/shared/api';
import { AgentsShell } from '../agents-shell';
import {
  AGENT_TYPES,
  DRAFTS,
  MODELS_CATALOGUE,
  mockRunArgs,
  mockRunStats,
} from '../agents-mock-data';
import { DESK, SUPPORT } from '../../../factories/_components/factories-mock-data';
import { AgentBuilderRoot } from './agent-builder-root';

const made = AGENT_TYPES[0]!;
let agents: typeof AGENT_TYPES;
let reads: string[];
let sent: { factory_id?: string } | null;

/** Leaves the builder's address as the browser's Back does, with no press inside the builder. */
const leave = () => act(() => window.history.replaceState(null, '', '/agents'));

beforeEach(() => {
  const replaceState = window.history.replaceState.bind(window.history);
  vi.spyOn(window.history, 'replaceState').mockImplementation((...args) => {
    replaceState(...args);
    window.dispatchEvent(new Event('test:url'));
  });
  window.history.replaceState(null, '', '/agents?agent=drf_1');
  agents = [];
  reads = [];
  sent = null;
  const payload = {
    name: 'Docs Writer',
    slug: 'docs-writer',
    system_prompt: 'Write docs.',
    model_id: MODELS_CATALOGUE[0]!.id,
    _builder: { step: 5 },
  };
  const none = () => HttpResponse.json({ data: [] });
  server.use(
    http.get('/api/agents/types/drafts', none),
    http.get('/api/agents/types/drafts/:id', () =>
      HttpResponse.json({ data: { ...DRAFTS[0], id: 'drf_1', payload } }),
    ),
    http.delete('/api/agents/types/drafts/:id', () => new HttpResponse(null, { status: 204 })),
    http.get('/api/agents/types', () => {
      reads.push('list');
      return HttpResponse.json({ data: agents });
    }),
    http.post('/api/agents/types', async ({ request }) => {
      sent = (await request.json()) as typeof sent;
      agents = [made];
      return HttpResponse.json({ data: made });
    }),
    http.get('/api/agents/types/:id', () => HttpResponse.json({ data: made })),
    http.get('/api/agents/runs/stats', () => {
      reads.push('stats');
      return HttpResponse.json({ data: mockRunStats([]) });
    }),
    http.get('/api/agents/insights', () => new HttpResponse(null, { status: 503 })),
    http.get('/api/models', () => HttpResponse.json({ data: MODELS_CATALOGUE })),
    http.get('/api/agents/connectors', none),
    http.get('/api/agents/factories', () => HttpResponse.json({ factories: [SUPPORT, DESK] })),
    http.get('/api/agents/environments', none),
    http.get('/api/skills/bundles', none),
    http.get('/api/agents/mcp-tools', () => HttpResponse.json({ servers: [], catalog: [] })),
  );
  renderWithProviders(
    <>
      <AgentsShell initialAgentTypes={[]} {...mockRunArgs([])} initialError={null} />
      <AgentBuilderRoot />
    </>,
    { scopes: ['agents:types:read', 'agents:types:autonomous:write'] },
  );
});

afterEach(() => {
  vi.restoreAllMocks();
  window.history.replaceState(null, '', '/');
});

async function create() {
  const button = await screen.findByRole('button', { name: 'Create agent' });
  await waitFor(() => expect(button).toBeEnabled());
  await userEvent.click(button);
  await screen.findByText('Agent created');
}

describe('the factory of a new agent', () => {
  const choice = () => screen.findByRole<HTMLSelectElement>('combobox', { name: 'Factory' });
  const toIdentity = async () => {
    await userEvent.click((await screen.findAllByRole('button', { name: /Identity/ }))[0]!);
    const select = await choice();
    await waitFor(() => expect(select).toBeEnabled());
    return select;
  };

  it('is General until another is chosen, and a repository’s cannot be', async () => {
    const select = await toIdentity();
    expect(select.value).toBe('general');
    expect(screen.getByRole('option', { name: 'Issue desk (from a repository)' })).toBeDisabled();
    await userEvent.selectOptions(select, 'Support');
    await userEvent.click((await screen.findAllByRole('button', { name: /Review & create/ }))[0]!);
    expect(await screen.findByText('Support')).toBeInTheDocument();
    await create();
    expect(sent?.factory_id).toBe(SUPPORT.id);
  });

  it('is the one the builder was opened from', async () => {
    leave();
    act(() => window.history.replaceState(null, '', `/agents?agent=new&factory=${SUPPORT.id}`));
    const select = await choice();
    await waitFor(() => expect(select).toBeEnabled());
    expect(select.value).toBe(SUPPORT.id);
  });

  it('is General when the one it was opened from takes no agent here', async () => {
    leave();
    act(() => window.history.replaceState(null, '', `/agents?agent=new&factory=${DESK.id}`));
    const select = await choice();
    await waitFor(() => expect(select).toBeEnabled());
    expect(select.value).toBe('general');
  });
});

describe('the builder of a person with a right in one factory', () => {
  const open = (rights: FactoryRight[]) => {
    server.use(
      http.get('/api/agents/factories', () =>
        HttpResponse.json({
          factories: [
            { ...SUPPORT, id: 'f-other', name: 'Other', rights: ['read'] },
            { ...SUPPORT, rights },
          ],
        }),
      ),
    );
    cleanup();
    window.history.replaceState(null, '', '/agents?agent=new');
    renderWithProviders(<AgentBuilderRoot />, {
      scopes: rights.map((right) => `factories:${SUPPORT.id}:${right}`),
    });
  };

  it('starts in that factory, with the identity it allows', async () => {
    open(['read', 'agents:delegated:write']);
    const select = await screen.findByRole<HTMLSelectElement>('combobox', { name: 'Factory' });
    await waitFor(() => expect(select.value).toBe(SUPPORT.id));
    expect(within(select).getByRole('option', { name: /^General/ })).toBeDisabled();
    expect(within(select).getByRole('option', { name: /^Other/ })).toBeDisabled();
    expect(screen.getByRole('radio', { name: /^Delegated/ })).toBeChecked();
    expect(screen.getByRole('radio', { name: /^Autonomous/ })).toBeDisabled();
  });
});

describe('the agents list behind the builder', () => {
  it('has the new agent and its run figures once the builder closes', async () => {
    await create();
    expect(reads).toEqual([]);
    await userEvent.click(screen.getAllByRole('button', { name: 'Close' }).at(-1)!);
    expect(await screen.findByText(made.name)).toBeInTheDocument();
    expect(screen.queryByText('No agents yet')).toBeNull();
    expect(reads).toEqual(['list', 'stats']);
  });

  it('has it as well when the builder is left with the browser', async () => {
    await create();
    leave();
    expect(await screen.findByText(made.name)).toBeInTheDocument();
  });

  it('is not read again when nothing was created', async () => {
    await screen.findByRole('button', { name: 'Create agent' });
    leave();
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(screen.getByText('No agents yet')).toBeInTheDocument();
    expect(reads).toEqual([]);
  });
});
