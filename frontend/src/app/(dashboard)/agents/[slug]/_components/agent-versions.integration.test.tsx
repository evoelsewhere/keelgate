import { describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import type { AgentConfigurationsResponse } from '@keelgate/shared/api';
import { AgentVersionsTab } from './agent-versions';
import { NOT_KEPT, RESTORED, VERSIONS, versionsOf } from './agent-versions-mock-data';

const serve = (answer: AgentConfigurationsResponse) => {
  const reads = vi.fn();
  server.use(
    http.get('/api/agents/types/at-1/configurations', () => {
      reads();
      return HttpResponse.json(answer);
    }),
  );
  return reads;
};

function render(agent: { declared?: boolean; repository?: string } = {}) {
  const onRestored = vi.fn();
  renderWithProviders(
    <AgentVersionsTab agent={{ id: 'at-1', declared: false, ...agent }} onRestored={onRestored} />,
  );
  return onRestored;
}

describe('AgentVersionsTab', () => {
  it('says in words what changed, and marks the version in use', async () => {
    serve(versionsOf(VERSIONS));
    render();
    const rows = await screen.findAllByRole('listitem');
    expect(rows).toHaveLength(4);
    expect(within(rows[0]!).getByText('Instructions changed')).toBeInTheDocument();
    expect(within(rows[0]!).getByText('Skills: 1 added, 1 removed, 1 updated')).toBeInTheDocument();
    expect(within(rows[0]!).getByText('In use')).toBeInTheDocument();
    expect(
      within(rows[1]!).getByText(
        'Model changed from anthropic/claude-haiku-4-5 to anthropic/claude-sonnet-4-6',
      ),
    ).toBeInTheDocument();
    expect(within(rows[2]!).getByText(/1 run,/)).toBeInTheDocument();
    expect(within(rows[3]!).getByText('First version')).toBeInTheDocument();
    expect(screen.getAllByText('In use')).toHaveLength(1);
  });

  it('opens the instructions as the lines that changed', async () => {
    serve(versionsOf(VERSIONS));
    render();
    const [toggle] = await screen.findAllByRole('button', { name: /^Show changes/ });
    await userEvent.click(toggle!);
    const added = document.querySelectorAll('[data-slot=diff-added]');
    expect(added).toHaveLength(2);
    expect(document.querySelectorAll('[data-slot=diff-removed]')).toHaveLength(1);
    expect(screen.getByText(/partner-skills:skills\/systematic-debugging@9d1c4e2/)).toBeVisible();
  });

  it('says plainly what was not kept, and offers no way back to it', async () => {
    serve(versionsOf(NOT_KEPT));
    render();
    const rows = await screen.findAllByRole('listitem');
    expect(
      within(rows[2]!).getByText('What the version before it held was not kept.'),
    ).toBeInTheDocument();
    expect(within(rows[2]!).getByRole('button', { name: /^Use this version/ })).toBeInTheDocument();
    expect(within(rows[3]!).getByText(/What this version held was not kept/)).toBeInTheDocument();
    expect(within(rows[3]!).queryByRole('button')).toBeNull();
  });

  it('brings a version back after a question, and names what is still different', async () => {
    const reads = serve(versionsOf(VERSIONS));
    let asked = '';
    server.use(
      http.post('/api/agents/types/at-1/configurations/:digest/restore', ({ params }) => {
        asked = String(params.digest);
        return HttpResponse.json(RESTORED);
      }),
    );
    const onRestored = render();
    const buttons = await screen.findAllByRole('button', { name: /^Use this version again/ });
    // The one in use has no way back to itself.
    expect(buttons).toHaveLength(3);
    await userEvent.click(buttons[1]!);
    const dialog = within(await screen.findByRole('dialog'));
    expect(
      dialog.getByText(/rights, connections, skills and environments stay as they are/),
    ).toBeInTheDocument();
    expect(asked).toBe('');
    await userEvent.click(dialog.getByRole('button', { name: 'Use this version' }));
    expect(
      await dialog.findByText('Still different from that version: skills and environments.'),
    ).toBeInTheDocument();
    expect(dialog.getByText(/^Instructions, model and effort brought back/)).toBeInTheDocument();
    expect(asked).toBe('d3');
    expect(onRestored).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(reads).toHaveBeenCalledTimes(2));
  });

  it('keeps the question open with the reason when it is refused', async () => {
    serve(versionsOf(VERSIONS));
    server.use(
      http.post('/api/agents/types/at-1/configurations/:digest/restore', () =>
        HttpResponse.json(
          { code: 'forbidden', message: 'you may not use the model' },
          { status: 403 },
        ),
      ),
    );
    const onRestored = render();
    const [button] = await screen.findAllByRole('button', { name: /^Use this version again/ });
    await userEvent.click(button!);
    const dialog = within(await screen.findByRole('dialog'));
    await userEvent.click(dialog.getByRole('button', { name: 'Use this version' }));
    expect(await dialog.findByText('You may not use the model')).toBeInTheDocument();
    expect(onRestored).not.toHaveBeenCalled();
  });

  it('sends the reader to the repository that holds the agent', async () => {
    serve(versionsOf(VERSIONS, false));
    render({ declared: true, repository: 'github.com/example-org/agents' });
    expect(
      await screen.findByRole('link', { name: 'github.com/example-org/agents' }),
    ).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /^Use this version/ })).toBeNull();
  });

  it('says which permission is missing', async () => {
    serve(versionsOf(VERSIONS, false));
    render();
    expect(await screen.findByText(/you need permission to change this agent/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /^Use this version/ })).toBeNull();
  });

  it('explains an agent that no run has started with yet', async () => {
    serve(versionsOf(VERSIONS.map((v) => ({ ...v, in_use: false }))));
    render();
    expect(await screen.findByText(/changed after its last run/)).toBeInTheDocument();
  });

  it('shows an empty list and a failed read as different things', async () => {
    serve(versionsOf([]));
    render();
    expect(await screen.findByText('No versions yet')).toBeInTheDocument();
    server.use(
      http.get('/api/agents/types/at-1/configurations', () =>
        HttpResponse.json({ message: 'no answer' }, { status: 500 }),
      ),
    );
    render();
    expect(await screen.findByText('Versions did not load')).toBeInTheDocument();
  });
});
