import { describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import type { EffectiveAccess } from '@keelgate/shared/api';
import { server } from '@keelgate/test-utils';
import { CODE_REVIEWER } from '../../_components/agents-mock-data';
import { toAgentTypeRow } from '../../_types';
import { AccessCard } from './agent-access-card';

const NOTHING: EffectiveAccess = {
  open: false,
  own_hosts: [],
  environments: [],
  environment_hosts: [],
  connector_egress: [],
  connectors: [],
  hosts: [],
};
const NONE = 'This agent has no access yet';
const FAILED = 'Connections and network access did not load.';
const LOADING = 'Loading connections and network access…';

const bare = { ...toAgentTypeRow(CODE_REVIEWER), grantScopes: [], mcpTools: [] };

/** Serves what the agent may reach, answer by answer; null fails the read. */
function serve(...answers: (Partial<EffectiveAccess> | null)[]) {
  const asked: string[] = [];
  server.use(
    http.get('/api/agents/types/:id/effective-access', ({ params }) => {
      const answer = answers[Math.min(asked.length, answers.length - 1)];
      asked.push(String(params.id));
      return answer
        ? HttpResponse.json({ data: { ...NOTHING, ...answer } })
        : HttpResponse.json({ message: 'down' }, { status: 503 });
    }),
  );
  return asked;
}

const group = (label: string) => screen.getByText(label).parentElement as HTMLElement;

describe('AccessCard', () => {
  it('lists the connections with their actions and repositories', async () => {
    serve({
      connectors: [
        {
          connection: 'github-acme',
          actions: ['contents:read', 'issues:write'],
          resources: ['acme/api', 'acme/web'],
        },
        { connection: 'github-all', actions: ['metadata:read'] },
      ],
      connector_egress: [
        { connection: 'github-acme', adapter: 'github_app', hosts: ['api.github.com'] },
        { connection: 'github-all', adapter: 'github_app', hosts: ['api.github.com'] },
      ],
      hosts: ['api.github.com'],
    });
    render(<AccessCard agent={bare} onAdd={vi.fn()} />);
    expect(await screen.findByText('github-acme')).toBeInTheDocument();
    const connections = within(group('Connections'));
    expect(connections.getByTitle('contents:read')).toBeInTheDocument();
    expect(connections.getByTitle('issues:write')).toBeInTheDocument();
    expect(connections.getByText('Only acme/api, acme/web')).toBeInTheDocument();
    expect(connections.getAllByText('Every repository the connection reaches')).toHaveLength(1);
    expect(screen.queryByText(NONE)).toBeNull();
  });

  it('lists the hosts and the environments they may come from', async () => {
    serve({
      hosts: ['docs.example.com'],
      environments: [{ id: 'e1', name: 'Go services', hosts: ['docs.example.com'] }],
    });
    render(<AccessCard agent={bare} />);
    expect(await screen.findByTitle('docs.example.com')).toBeInTheDocument();
    expect(within(group('Network')).getByText('Runs in Go services')).toBeInTheDocument();
  });

  it('says that an agent with open access may reach any host', async () => {
    serve({ open: true });
    render(<AccessCard agent={bare} />);
    expect(await screen.findByText('Any host')).toBeInTheDocument();
    expect(screen.queryByText(NONE)).toBeNull();
  });

  it('lists the models and every MCP tool the agent holds, each once', async () => {
    serve({});
    const tool = 'mcp:github:pull_requests.get:use';
    render(
      <AccessCard
        agent={{ ...bare, grantScopes: ['inference:invoke', tool], mcpTools: [tool, 'mcp:x:use'] }}
      />,
    );
    expect(await screen.findByText('No direct network access')).toBeInTheDocument();
    expect(within(group('Models')).getByTitle('inference:invoke')).toBeInTheDocument();
    expect(within(group('MCP tools')).getAllByTitle(tool)).toHaveLength(1);
    expect(within(group('MCP tools')).getByTitle('mcp:x:use')).toBeInTheDocument();
    expect(screen.queryByText('Other')).toBeNull();
  });

  it('never calls the agent without access while it loads or after a failed read', async () => {
    const asked = serve(null, {});
    render(<AccessCard agent={bare} />);
    expect(screen.getByText(LOADING)).toBeInTheDocument();
    expect(screen.queryByText(NONE)).toBeNull();

    expect(await screen.findByText(FAILED)).toBeInTheDocument();
    expect(screen.queryByText(NONE)).toBeNull();

    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByText(NONE)).toBeInTheDocument();
    expect(asked).toEqual([bare.id, bare.id]);
  });

  it('offers to add access to a person who may', async () => {
    serve({});
    const onAdd = vi.fn();
    const { rerender } = render(<AccessCard agent={bare} onAdd={onAdd} />);
    await userEvent.click(await screen.findByRole('button', { name: 'Add access' }));
    expect(onAdd).toHaveBeenCalled();
    rerender(<AccessCard agent={bare} />);
    expect(screen.queryByRole('button', { name: 'Add access' })).toBeNull();
  });

  it('reads the access again once the agent was changed', async () => {
    const asked = serve({}, { open: true });
    const { rerender } = render(<AccessCard agent={bare} />);
    expect(await screen.findByText(NONE)).toBeInTheDocument();
    rerender(<AccessCard agent={{ ...bare, updatedAt: '2026-12-25T00:00:00Z' }} />);
    expect(screen.queryByText(NONE)).toBeNull();
    expect(await screen.findByText('Any host')).toBeInTheDocument();
    await waitFor(() => expect(asked).toHaveLength(2));
  });
});
