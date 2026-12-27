import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';

import { ProposeDialog } from './propose-dialog';
import { DESK, PROPOSALS } from './factories-mock-data';

const AT = `/api/agents/factories/${DESK.id}/proposals`;
const refresh = vi.fn();
const onCancel = vi.fn();
const onDone = vi.fn();
let sent: unknown[];

beforeEach(() => {
  vi.clearAllMocks();
  sent = [];
  server.use(
    http.post(AT, async ({ request }) => {
      sent.push(await request.json());
      return HttpResponse.json(PROPOSALS[0], { status: 201 });
    }),
  );
  renderWithProviders(
    <ProposeDialog
      into={{ factory: DESK, open: [], refresh }}
      kind="agents"
      itemId="at-builder"
      name="Builder"
      change={{ reasoning_effort: 'high' }}
      onCancel={onCancel}
      onDone={onDone}
    />,
  );
});

const send = (name = 'Open pull request') => userEvent.click(screen.getByRole('button', { name }));

describe('a proposed change', () => {
  it('is sent with its title, and leads to the pull request', async () => {
    const title = screen.getByRole('textbox', { name: 'Title of the pull request' });
    expect(title).toHaveValue('Change Builder');
    await userEvent.clear(title);
    expect(screen.getByRole('button', { name: 'Open pull request' })).toBeDisabled();
    await userEvent.type(title, 'Think longer');
    await send();
    expect(await screen.findByRole('link', { name: 'example-org/issue-desk#58' })).toHaveAttribute(
      'href',
      PROPOSALS[0]!.url,
    );
    expect(sent).toEqual([
      {
        kind: 'agents',
        item_id: 'at-builder',
        change: { reasoning_effort: 'high' },
        title: 'Think longer',
      },
    ]);
    expect(refresh).toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', { name: 'Done' }));
    expect(onDone).toHaveBeenCalled();
    expect(onCancel).not.toHaveBeenCalled();
  });

  it('says that the file moved on before it is sent on top of that', async () => {
    server.use(
      http.post(AT, async ({ request }) => {
        const body = (await request.json()) as { on_top?: boolean };
        sent.push(body.on_top);
        return body.on_top
          ? HttpResponse.json(PROPOSALS[0], { status: 201 })
          : HttpResponse.json(
              {
                message: 'agents/builder.yaml says something else about this in the branch',
                details: { reason: 'file_moved', url: 'https://github.com/x/commits' },
              },
              { status: 409 },
            );
      }),
    );
    await send();
    expect(await screen.findByRole('link', { name: 'See what changed' })).toHaveAttribute(
      'href',
      'https://github.com/x/commits',
    );
    expect(sent).toEqual([undefined]);
    await send('Open it all the same');
    await screen.findByText('Pull request opened');
    expect(sent).toEqual([undefined, true]);
  });

  it('says why it was refused, and closes without a change', async () => {
    server.use(
      http.post(AT, () =>
        HttpResponse.json({ message: 'you may not write to this repository' }, { status: 403 }),
      ),
    );
    await send();
    expect(await screen.findByText('You may not write to this repository')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    await waitFor(() => expect(onCancel).toHaveBeenCalled());
    expect(onDone).not.toHaveBeenCalled();
  });
});
