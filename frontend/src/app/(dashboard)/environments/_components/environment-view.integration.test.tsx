/** What runs used and what the setup script did, as the view of an environment shows them. */
import { describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { EnvironmentView } from './environment-view';
import { MOCK_ENVIRONMENTS, MOCK_SETUP_AGENTS, MOCK_SETUP_RESULTS } from './environments-mock-data';

const review = MOCK_ENVIRONMENTS.find((e) => e.name === 'Code review')!;

function show({ canWrite = true, onApplySize = vi.fn(), results = MOCK_SETUP_RESULTS } = {}) {
  const cleared = vi.fn();
  server.use(
    http.get('/api/agents/environments/:id/setup', () =>
      HttpResponse.json({ data: results }),
    ),
    http.delete('/api/agents/environments/:id/setup', () => {
      cleared();
      return new HttpResponse(null, { status: 204 });
    }),
    http.get('/api/agents/types', () => HttpResponse.json({ data: MOCK_SETUP_AGENTS })),
  );
  renderWithProviders(
    <EnvironmentView
      environment={review}
      images={null}
      canWrite={canWrite}
      onApplySize={onApplySize}
      onClose={vi.fn()}
    />,
  );
  return { dialog: within(screen.getByRole('dialog')), cleared, onApplySize };
}

describe('EnvironmentView', () => {
  it('says what runs used, names the service that ran out and applies the suggestion', async () => {
    const { dialog, onApplySize } = show();
    expect(
      dialog.getByText('14 runs of the last 30 days used at most 2.4 GB of 8 GB of memory.'),
    ).toBeInTheDocument();
    expect(dialog.getByText(/ran out of memory in 2 runs, with a limit of 512 MB/)).toBeVisible();
    await userEvent.click(dialog.getByRole('button', { name: 'Apply Medium' }));
    expect(onApplySize).toHaveBeenCalledWith('medium');
  });

  it('lists a result for each agent, with output on demand and hidden output said', async () => {
    const { dialog } = show();
    const link = await dialog.findByRole('link', { name: 'Code reviewer' });
    expect(link).toHaveAttribute('href', '/agents/code-review');
    expect(dialog.getByText('Failed with exit code 2')).toBeInTheDocument();
    expect(dialog.getByText('Timed out or cut short')).toBeInTheDocument();
    expect(dialog.getByText(/Output is hidden: this agent acts for a person/)).toBeInTheDocument();
    expect(dialog.queryByText(/403 Forbidden/)).toBeNull();
    await userEvent.click(dialog.getByRole('button', { name: 'Show the end of its output' }));
    expect(dialog.getByText(/403 Forbidden/)).toBeInTheDocument();
  });

  it('says that output is hidden from a person who may not see the runs', async () => {
    const { dialog } = show({
      results: [{ ...MOCK_SETUP_RESULTS[1]!, output: undefined, output_hidden: true }],
    });
    expect(await dialog.findByText(/you may not see the runs of this agent/)).toBeInTheDocument();
  });

  it('clears the results after a confirmation that says what follows', async () => {
    const { dialog, cleared } = show();
    await userEvent.click(await dialog.findByRole('button', { name: 'Clear results' }));
    const confirm = within(screen.getByRole('dialog', { name: 'Clear the setup results?' }));
    expect(confirm.getByText(/runs again on the next run/)).toBeInTheDocument();
    expect(cleared).not.toHaveBeenCalled();
    await userEvent.click(confirm.getByRole('button', { name: 'Clear results' }));
    await waitFor(() => expect(cleared).toHaveBeenCalled());
    expect(await screen.findByText(/Nothing is kept/)).toBeInTheDocument();
  });

  it('offers no clearing to a person who may not write', async () => {
    const { dialog } = show({ canWrite: false });
    await dialog.findByRole('link', { name: 'Code reviewer' });
    expect(dialog.queryByRole('button', { name: 'Clear results' })).toBeNull();
  });
});
