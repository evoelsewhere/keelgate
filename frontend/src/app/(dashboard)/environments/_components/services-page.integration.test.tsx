import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';

const refresh = vi.fn();
vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: vi.fn(), replace: vi.fn(), refresh }),
}));

import { ServicesPage } from './services-page';
import { SERVICE_LIST } from './services-mock-data';

const WRITE = ['platform:sandbox-images:write'];
const show = (props: Partial<Parameters<typeof ServicesPage>[0]> = {}, scopes = WRITE) =>
  renderWithProviders(
    <ServicesPage services={SERVICE_LIST} apiAuthoring error={null} {...props} />,
    {
      scopes,
    },
  );

async function act(name: string, item: string) {
  await userEvent.click(screen.getByRole('button', { name: `Actions for ${name}` }));
  await userEvent.click(await screen.findByRole('menuitem', { name: item }));
}

describe('ServicesPage', () => {
  // A test that ends with a dialog open leaves the lock it put on the page.
  beforeEach(() => document.body.removeAttribute('style'));

  it('offers no change without the scope', () => {
    show({}, []);
    expect(screen.queryByRole('button', { name: /^Actions for/ })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Add service/ })).toBeDisabled();
  });

  it('checks the image, says where the service must listen and adds it', async () => {
    let added: Record<string, unknown> | undefined;
    server.use(
      http.post('/api/agents/sandbox-service-check', () =>
        HttpResponse.json({
          image: 'r.example/q:1',
          digest: `sha256:${'f'.repeat(64)}`,
          user: '1001',
          ports: [5672, 15672],
          command: ['serve'],
          volumes: ['/data'],
        }),
      ),
      http.post('/api/agents/sandbox-services', async ({ request }) => {
        added = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ name: 'queue' }, { status: 201 });
      }),
    );
    show({ services: [] });
    await userEvent.click(screen.getByRole('button', { name: /Add service/ }));
    const dialog = within(await screen.findByRole('dialog'));
    // Only the image is asked until it was read.
    expect(dialog.queryByLabelText('Name')).not.toBeInTheDocument();
    await userEvent.type(dialog.getByLabelText('Image reference'), 'r.example/q:1');
    await userEvent.click(dialog.getByRole('button', { name: 'Check' }));
    await dialog.findByText(/The image can be read/);
    expect(dialog.getByText(/must listen on 127\.0\.0\.1 only/)).toBeInTheDocument();
    expect(dialog.getByLabelText('Name')).toHaveValue('q');
    expect(dialog.getByLabelText('Port')).toHaveValue('5672');
    expect(
      dialog.getByText(/Runs as 1001:1001, 512Mi, 60 s to start, command serve/),
    ).toBeInTheDocument();
    await userEvent.clear(dialog.getByLabelText('Name'));
    await userEvent.type(dialog.getByLabelText('Name'), 'queue');

    await userEvent.type(dialog.getByLabelText('Description'), 'A queue.');
    await userEvent.type(dialog.getByLabelText('How an agent uses it'), 'Use $QUEUE_URL.');
    await userEvent.click(dialog.getByRole('button', { name: 'Advanced' }));
    await userEvent.type(
      dialog.getByLabelText('Variables given to the sandbox'),
      'QUEUE_URL=amqp://localhost:5672/?a=b',
    );
    await userEvent.click(dialog.getByRole('button', { name: 'Add service' }));

    await waitFor(() => expect(refresh).toHaveBeenCalled());
    expect(added).toMatchObject({
      name: 'queue',
      port: 5672,
      also_ports: [15672],
      user: '1001:1001',
      command: ['serve'],
      volumes: ['/data'],
      tmpfs: ['/tmp'],
      variables: { QUEUE_URL: 'amqp://localhost:5672/?a=b' },
    });
    expect(added).not.toHaveProperty('password');
    // Typing into ten fields takes longer than the default on a busy machine.
  }, 30_000);

  it('changes a service on the version it read and keeps the saved sign-in', async () => {
    let changed: Record<string, unknown> | undefined;
    server.use(
      http.patch('/api/agents/sandbox-services/billing-stub', async ({ request }) => {
        changed = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json(
          { code: 'validation', message: 'give the user as uid:gid', details: { field: 'user' } },
          { status: 422 },
        );
      }),
    );
    show();
    await act('billing-stub', 'Edit');
    const dialog = within(await screen.findByRole('dialog'));
    expect(dialog.queryByLabelText('User (uid:gid)')).not.toBeInTheDocument();
    fireEvent.change(dialog.getByLabelText('Port'), { target: { value: '9099' } });
    await userEvent.click(dialog.getByRole('button', { name: 'Save' }));
    // The refusal is of a folded field, so its part opens.
    expect(await dialog.findByText('Give the user as uid:gid')).toBeInTheDocument();
    expect(dialog.getByLabelText('User (uid:gid)')).toHaveValue('1000:1000');
    // What was not changed is not sent, the sign-in included, and keeps its value.
    expect(changed).toEqual({ version: 3, port: 9099 });
  });

  it('names the environments that keep a service from being deleted', async () => {
    server.use(
      http.delete('/api/agents/sandbox-services/billing-stub', () =>
        HttpResponse.json(
          { code: 'service_in_use', message: 'in use', details: { environments: ['Payments'] } },
          { status: 409 },
        ),
      ),
    );
    show();
    await act('billing-stub', 'Delete');
    await userEvent.click(await screen.findByRole('button', { name: 'Delete service' }));
    expect(await screen.findByText(/Take it out of them first/)).toBeInTheDocument();
  });
});
