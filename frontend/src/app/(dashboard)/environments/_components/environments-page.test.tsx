import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import { VIEWPORT, setViewportWidth } from '@keelgate/test-utils/viewport';
import { EnvironmentsPage } from './environments-page';
import type { EnvironmentRow } from '../_types';

const refresh = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ refresh }) }));

const deleteEnvironment = vi.fn();
vi.mock('../_services/environments-api', () => ({
  deleteEnvironment: (id: string) => deleteEnvironment(id),
  createEnvironment: vi.fn(),
  updateEnvironment: vi.fn(),
  previewEnvironmentAccess: () => new Promise(() => {}),
  fetchSetupResults: () => Promise.resolve({ results: [], error: null }),
  fetchAgentsById: () => Promise.resolve(new Map()),
}));

const row = (id: string, name: string, sandboxImage: string): EnvironmentRow => ({
  id,
  slug: id,
  name,
  description: '',
  sandboxImage,
  size: { cpu: '2', memory: '4Gi', disk: '10Gi' },
  egressHosts: [],
  connectors: [],
  createdAt: '',
  updatedAt: '',
  declared: false,
});

/** Opens a row's menu, as a person with a keyboard does. */
const openMenu = async (name: string) => {
  screen.getByRole('button', { name: `Actions for ${name}` }).focus();
  await userEvent.keyboard('{Enter}');
};
const writer = { scopes: ['agents:environments:read', 'agents:environments:write'] };

const ROWS = [
  row('a', 'Go services', 'acme-go'),
  row('b', 'Plain', 'keelgate-base'),
  row('c', 'Ops', 'acme-ops'),
];
const IMAGES = [
  { name: 'keelgate-base', description: '', image: 'r/base', valid: true, warm: true },
  { name: 'acme-go', description: '', image: 'r/go', valid: true, warm: false },
  {
    name: 'acme-ops',
    description: '',
    image: 'r/ops',
    valid: false,
    problem: 'runs as root',
    warm: false,
  },
];

describe('EnvironmentsPage', () => {
  beforeEach(() => setViewportWidth(VIEWPORT.desktop));
  afterEach(() => vi.restoreAllMocks());

  it('shows each image, its warning in a few words and the size in full', () => {
    renderWithProviders(
      <EnvironmentsPage rows={ROWS} connections={[]} images={IMAGES} sizes={null} error={null} />,
    );
    expect(screen.getByText('acme-go')).toBeInTheDocument();
    expect(screen.getByText('keelgate-base')).toBeInTheDocument();
    expect(screen.getByText('Runs as root')).toBeInTheDocument();
    expect(screen.getAllByText('2 CPU, 4 GB, 10 GB disk')).toHaveLength(3);
  });

  it('says in a few words that an environment does not fit, with the reason on hover', () => {
    const reason = 'Needs 14 GB of memory with its software, and the largest size is 13 GB.';
    renderWithProviders(
      <EnvironmentsPage
        rows={[{ ...row('a', 'Go services', 'acme-go'), fit: { ok: false, reason } }]}
        connections={[]}
        images={IMAGES}
        sizes={null}
        error={null}
      />,
    );
    expect(screen.getByTitle(`Does not fit. ${reason}`)).toHaveTextContent(/^Does not fit$/);
  });

  it('says "Any host" for a wildcard, and names the first host and the rest one press away', async () => {
    renderWithProviders(
      <EnvironmentsPage
        rows={[
          { ...ROWS[0]!, egressHosts: ['*'] },
          { ...ROWS[1]!, egressHosts: ['api.github.com', 'pkg.go.dev', 'docs.example.com'] },
          { ...ROWS[2]!, egressHosts: [], connectors: [] },
        ]}
        connections={[]}
        images={IMAGES}
        sizes={null}
        error={null}
      />,
    );
    expect(screen.getByText('Any host')).toBeInTheDocument();
    expect(screen.getByText('api.github.com')).toBeInTheDocument();
    expect(screen.queryByText('pkg.go.dev')).toBeNull();
    expect(screen.getByText('Nothing outside the sandbox')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'All 3 hosts of Plain' }));
    expect(await screen.findByText('pkg.go.dev')).toBeInTheDocument();
    // Opening the list does not open the environment behind it.
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
  });

  it.each([
    [['agents:environments:read'], false],
    [['agents:environments:read', 'agents:environments:write'], true],
  ])('with %j enables write controls: %s', async (scopes, may) => {
    renderWithProviders(
      <EnvironmentsPage rows={ROWS} connections={[]} images={IMAGES} sizes={null} error={null} />,
      { scopes },
    );
    expect(
      !(screen.getByRole('button', { name: /new environment/i }) as HTMLButtonElement).disabled,
    ).toBe(may);
    await openMenu('Go services');
    expect(screen.getByRole('menuitem', { name: 'View' })).toBeInTheDocument();
    expect(screen.queryByRole('menuitem', { name: 'Edit' }) !== null).toBe(may);
    expect(screen.queryByRole('menuitem', { name: 'Delete' }) !== null).toBe(may);
  });

  it('shows the environment as text to a person who may not change it', async () => {
    renderWithProviders(
      <EnvironmentsPage rows={ROWS} connections={[]} images={IMAGES} sizes={null} error={null} />,
      { scopes: ['agents:environments:read'] },
    );
    await userEvent.click(screen.getByLabelText('Open Ops'));
    const dialog = within(screen.getByRole('dialog', { name: 'Ops' }));
    expect(dialog.getByText('runs as root')).toBeInTheDocument();
    expect(dialog.queryByRole('textbox')).toBeNull();
  });

  it('shows a declared environment as managed in git with no edit or delete', async () => {
    renderWithProviders(
      <EnvironmentsPage
        rows={[{ ...ROWS[0]!, declared: true }, ROWS[1]!]}
        connections={[]}
        images={IMAGES}
        sizes={null}
        error={null}
      />,
      writer,
    );
    expect(screen.getByText('Managed in git')).toBeInTheDocument();
    await openMenu('Go services');
    expect(screen.getByRole('menuitem', { name: 'View' })).toBeInTheDocument();
    expect(screen.queryByRole('menuitem', { name: 'Edit' })).toBeNull();
    expect(screen.queryByRole('menuitem', { name: 'Delete' })).toBeNull();
  });

  it('in a locked tenant hides every write control and says why', () => {
    renderWithProviders(
      <EnvironmentsPage rows={ROWS} connections={[]} images={IMAGES} sizes={null} error={null} />,
      { apiAuthoring: false },
    );
    expect(screen.queryByRole('button', { name: /new environment/i })).not.toBeInTheDocument();
    expect(screen.getByText(/configuration repository/)).toBeInTheDocument();
  });

  it('keeps the slug for the menu and the dialog, out of the list', () => {
    renderWithProviders(
      <EnvironmentsPage
        rows={[{ ...ROWS[0]!, slug: 'go-services' }]}
        connections={[]}
        images={IMAGES}
        sizes={null}
        error={null}
      />,
    );
    expect(screen.getByText('Go services')).toBeInTheDocument();
    expect(screen.queryByText('go-services')).toBeNull();
  });

  it('searches only a list too long to take in at a glance', () => {
    const many = Array.from({ length: 6 }, (_, i) => row(`e${i}`, `Env ${i}`, 'acme-go'));
    const { unmount } = renderWithProviders(
      <EnvironmentsPage rows={ROWS} connections={[]} images={IMAGES} sizes={null} error={null} />,
    );
    expect(screen.queryByPlaceholderText('Search environments…')).toBeNull();
    unmount();
    renderWithProviders(
      <EnvironmentsPage rows={many} connections={[]} images={IMAGES} sizes={null} error={null} />,
    );
    expect(screen.getByPlaceholderText('Search environments…')).toBeInTheDocument();
  });

  it('says that the environments did not load, and reads them again', () => {
    renderWithProviders(
      <EnvironmentsPage
        rows={[]}
        connections={[]}
        images={null}
        sizes={null}
        error="The agents service did not answer."
      />,
    );
    expect(screen.getByText('Environments did not load')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(refresh).toHaveBeenCalled();
  });

  it('offers the first environment once, from the empty list', () => {
    renderWithProviders(
      <EnvironmentsPage rows={[]} connections={[]} images={IMAGES} sizes={null} error={null} />,
      writer,
    );
    expect(screen.getByText('No environments yet')).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: /new environment/i })).toHaveLength(1);
  });

  it('refreshes after deleting an unattached environment', async () => {
    deleteEnvironment.mockResolvedValue({ error: null });
    renderWithProviders(
      <EnvironmentsPage rows={ROWS} connections={[]} images={IMAGES} sizes={null} error={null} />,
      writer,
    );
    await openMenu('Plain');
    await userEvent.click(screen.getByRole('menuitem', { name: 'Delete' }));
    fireEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: 'Delete environment' }),
    );
    await vi.waitFor(() => expect(refresh).toHaveBeenCalled());
  });
});

describe('EnvironmentsPage on a phone', () => {
  beforeEach(() => setViewportWidth(VIEWPORT.phone));
  afterEach(() => vi.restoreAllMocks());

  const page = (rows = ROWS, options: Parameters<typeof renderWithProviders>[1] = {}) =>
    renderWithProviders(
      <EnvironmentsPage rows={rows} connections={[]} images={IMAGES} sizes={null} error={null} />,
      options,
    );

  it('lists a card per environment, not a table, with the image problem on it', () => {
    page();
    expect(screen.queryByRole('table')).toBeNull();
    expect(screen.queryByRole('columnheader')).toBeNull();
    expect(screen.getByText('3 environments')).toBeInTheDocument();
    expect(screen.getByText('acme-go, 2 CPU, 4 GB, 10 GB disk')).toBeInTheDocument();
    expect(screen.getByText('Runs as root')).toBeInTheDocument();
  });

  it('searches the cards', () => {
    page([...ROWS, ...ROWS.map((r) => ({ ...r, id: `${r.id}2`, name: `${r.name} two` }))]);
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search environments…' }), {
      target: { value: 'ops' },
    });
    expect(screen.getByText('Ops')).toBeInTheDocument();
    expect(screen.queryByText('Plain')).toBeNull();
    expect(screen.getByText('2 of 6 environments')).toBeInTheDocument();
  });

  it('keeps the card actions: delete confirms and refreshes', async () => {
    deleteEnvironment.mockResolvedValue({ error: null });
    page(ROWS, writer);
    await openMenu('Plain');
    await userEvent.click(screen.getByRole('menuitem', { name: 'Delete' }));
    fireEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: 'Delete environment' }),
    );
    await vi.waitFor(() => expect(refresh).toHaveBeenCalled());
  });

  it('writes the further hosts as words, since the row opens them all', () => {
    page([{ ...ROWS[0]!, egressHosts: ['api.github.com', 'pkg.go.dev', 'docs.example.com'] }]);
    expect(screen.getByText('api.github.com and 2 more')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /All 3 hosts/ })).toBeNull();
  });

  it('keeps what the table shows about reach, each connection by name', () => {
    page([
      {
        ...ROWS[0]!,
        connectors: [{ connection: 'github', actions: ['read'], resources: ['a/b'] }],
      },
    ]);
    expect(screen.getByText('github (1 resource)')).toBeInTheDocument();
  });

  it('gives a managed-in-git environment no edit or delete', async () => {
    page([{ ...ROWS[0]!, declared: true }, ROWS[1]!], writer);
    expect(screen.getByText('Managed in git')).toBeInTheDocument();
    await openMenu('Go services');
    expect(screen.queryByRole('menuitem', { name: 'Delete' })).toBeNull();
  });
});
