import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, within } from '@testing-library/react';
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

  it('shows each image, its validity and the size', () => {
    renderWithProviders(
      <EnvironmentsPage rows={ROWS} connections={[]} images={IMAGES} sizes={null} error={null} />,
    );
    expect(screen.getByText('acme-go')).toBeInTheDocument();
    expect(screen.getByText('keelgate-base')).toBeInTheDocument();
    expect(screen.getByText('runs as root')).toBeInTheDocument();
    expect(screen.getAllByText('2 CPU · 4Gi memory · 10Gi disk')).toHaveLength(3);
  });

  it.each([
    [['agents:environments:read'], false],
    [['agents:environments:read', 'agents:environments:write'], true],
  ])('with %j enables write controls: %s', (scopes, shown) => {
    renderWithProviders(
      <EnvironmentsPage rows={ROWS} connections={[]} images={IMAGES} sizes={null} error={null} />,
      { scopes },
    );
    expect(
      !(screen.getByRole('button', { name: /new environment/i }) as HTMLButtonElement).disabled,
    ).toBe(shown);
    expect(
      !(screen.getByRole('button', { name: `Delete ${ROWS[0]!.name}` }) as HTMLButtonElement)
        .disabled,
    ).toBe(shown);
  });

  it('shows a declared environment as managed in git with no edit or delete', () => {
    renderWithProviders(
      <EnvironmentsPage
        rows={[{ ...ROWS[0]!, declared: true }, ROWS[1]!]}
        connections={[]}
        images={IMAGES}
        sizes={null}
        error={null}
      />,
    );
    expect(screen.getByText('Managed in git')).toBeInTheDocument();
    expect(screen.queryByLabelText(`Delete ${ROWS[0]!.name}`)).not.toBeInTheDocument();
    expect(screen.queryByLabelText(`Edit ${ROWS[0]!.name}`)).not.toBeInTheDocument();
    expect(screen.getByLabelText(`Delete ${ROWS[1]!.name}`)).toBeInTheDocument();
  });

  it('in a locked tenant hides every write control and says why', () => {
    renderWithProviders(
      <EnvironmentsPage rows={ROWS} connections={[]} images={IMAGES} sizes={null} error={null} />,
      { apiAuthoring: false },
    );
    expect(screen.queryByRole('button', { name: /new environment/i })).not.toBeInTheDocument();
    expect(screen.queryByLabelText(`Delete ${ROWS[0]!.name}`)).not.toBeInTheDocument();
    expect(screen.getByText(/configuration repository/)).toBeInTheDocument();
  });

  it('shows each slug under its name', () => {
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
    expect(screen.getByText('go-services')).toBeInTheDocument();
  });

  it('refreshes after deleting an unattached environment', async () => {
    deleteEnvironment.mockResolvedValue({ error: null });
    renderWithProviders(
      <EnvironmentsPage rows={ROWS} connections={[]} images={IMAGES} sizes={null} error={null} />,
    );
    fireEvent.click(screen.getByLabelText('Delete Plain'));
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
    expect(screen.getByText('acme-go')).toBeInTheDocument();
    expect(screen.getByText('runs as root')).toBeInTheDocument();
    expect(screen.getAllByText('2 CPU · 4Gi memory · 10Gi disk')).toHaveLength(3);
  });

  it('searches the cards', () => {
    page();
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search environments…' }), {
      target: { value: 'ops' },
    });
    expect(screen.getByText('Ops')).toBeInTheDocument();
    expect(screen.queryByText('Plain')).toBeNull();
    expect(screen.getByText('1 of 3 environments')).toBeInTheDocument();
  });

  it('keeps the card actions: delete confirms and refreshes', async () => {
    deleteEnvironment.mockResolvedValue({ error: null });
    page(ROWS, { scopes: ['agents:environments:read', 'agents:environments:write'] });
    fireEvent.click(screen.getByRole('button', { name: 'Delete Plain' }));
    fireEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: 'Delete environment' }),
    );
    await vi.waitFor(() => expect(refresh).toHaveBeenCalled());
  });

  it('keeps what the table shows: the description and each connector by name', () => {
    page([
      {
        ...ROWS[0]!,
        description: 'Go toolchain',
        connectors: [{ connection: 'github', actions: ['read'], resources: ['a/b'] }],
      },
    ]);
    expect(screen.getByText('Go toolchain')).toBeInTheDocument();
    expect(screen.getByText('github · 1 resource')).toBeInTheDocument();
  });

  it('gives a managed-in-git environment no edit or delete', () => {
    page([{ ...ROWS[0]!, declared: true }, ROWS[1]!]);
    expect(screen.getByText('Managed in git')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: `Delete ${ROWS[0]!.name}` })).toBeNull();
    expect(screen.getByRole('button', { name: `Delete ${ROWS[1]!.name}` })).toBeInTheDocument();
  });
});
