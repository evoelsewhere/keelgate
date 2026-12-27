import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import type { FactoryPeople } from '@keelgate/shared/api';

const search = vi.hoisted(() => vi.fn());
vi.mock('../../../policy/_actions/grants', () => ({ searchUsersAction: search }));

import { PeopleTab } from './people-tab';
import { PEOPLE, SUPPORT } from '../factories-mock-data';

let people: FactoryPeople;
let asked: string[];
const ADMIN = ['platform:grants:read', 'platform:grants:write'];
const open = (scopes = ADMIN, rights = SUPPORT.rights!) =>
  renderWithProviders(<PeopleTab factory={{ ...SUPPORT, rights }} />, { scopes });
const person = (name: string) => screen.findByRole('combobox', { name: `Role of ${name}` });

beforeEach(() => {
  people = structuredClone(PEOPLE);
  asked = [];
  search.mockResolvedValue({
    ok: true,
    data: [{ id: 'usr_new', email: 'ida@keelgate.example', display_name: 'Ida Berg' }],
  });
  const at = '/api/policy/factories/:id/people';
  server.use(
    http.get(at, () => HttpResponse.json(people)),
    http.put(`${at}/:principal`, async ({ request, params }) => {
      asked.push(`${params['id']} ${params['principal']} ${await request.text()}`);
      return HttpResponse.json({ message: 'cannot grant scopes you do not hold' }, { status: 403 });
    }),
    http.delete(`${at}/:principal`, ({ params }) => {
      asked.push(`${params['id']} without ${params['principal']}`);
      people.people = people.people.filter((p) => p.principal_id !== params['principal']);
      return new HttpResponse(null, { status: 204 });
    }),
  );
});

describe('the people of a factory', () => {
  it('says who has access and which of it comes from elsewhere', async () => {
    open();
    expect(await person('Maya Chen')).toHaveValue('runner');
    expect(await person('Tomas Lind')).toHaveValue('viewer');
    const elsewhere = within(screen.getByRole('list', { name: 'Access from elsewhere' }));
    expect(elsewhere.getAllByRole('listitem').map((row) => row.textContent)).toEqual([
      'Dev OperatorBy another grantRunner',
      'platform-adminA role that is built inManager',
      'support-leadsA role of the organizationViewer',
    ]);
    expect(elsewhere.queryByRole('combobox')).not.toBeInTheDocument();
  });

  it('says why a role was not changed, and keeps the one there is', async () => {
    open();
    await userEvent.selectOptions(await person('Tomas Lind'), 'Runner');
    expect(await screen.findByText('Cannot grant scopes you do not hold')).toBeInTheDocument();
    expect(await person('Tomas Lind')).toHaveValue('viewer');
    expect(asked).toEqual([`${SUPPORT.id} usr_b2c840 {"role":"runner"}`]);
  });

  it('takes a role away once it is confirmed', async () => {
    open();
    await userEvent.click(await screen.findByRole('button', { name: 'Remove Tomas Lind' }));
    expect(asked).toEqual([]);
    await userEvent.click(await screen.findByRole('button', { name: 'Remove' }));
    await waitFor(() => expect(screen.queryByText('Tomas Lind')).not.toBeInTheDocument());
    expect(asked).toEqual([`${SUPPORT.id} without usr_b2c840`]);
  });

  it('adds a person as a viewer unless another role is chosen', async () => {
    people = { ...PEOPLE, people: [] };
    server.use(
      http.put('/api/policy/factories/:id/people/:principal', async ({ request }) => {
        const role = ((await request.json()) as { role: 'viewer' }).role;
        people = {
          ...people,
          people: [{ principal_id: 'usr_new', role }],
          names: { usr_new: 'Ida Berg' },
        };
        return HttpResponse.json(people.people[0]);
      }),
    );
    open();
    await userEvent.click(await screen.findByRole('button', { name: 'Add person' }));
    const dialog = within(await screen.findByRole('dialog'));
    expect(dialog.getByRole('button', { name: 'Add' })).toBeDisabled();
    await userEvent.click(await dialog.findByText('Ida Berg'));
    await userEvent.click(dialog.getByRole('button', { name: 'Add' }));
    expect(await person('Ida Berg')).toHaveValue('viewer');
  });

  it('does not offer who has a role there already', async () => {
    const maya = {
      id: PEOPLE.people[0]!.principal_id,
      email: 'maya@keelgate.example',
      display_name: 'Maya Chen',
    };
    const ida = { id: 'usr_new', email: 'ida@keelgate.example', display_name: 'Ida Berg' };
    search.mockResolvedValue({ ok: true, data: [maya, ida] });
    open();
    await userEvent.click(await screen.findByRole('button', { name: 'Add person' }));
    const dialog = within(await screen.findByRole('dialog'));
    expect(await dialog.findByText('Ida Berg')).toBeInTheDocument();
    expect(dialog.queryByText('Maya Chen')).not.toBeInTheDocument();
    search.mockResolvedValue({ ok: true, data: [maya] });
    await userEvent.type(dialog.getByRole('searchbox'), 'maya');
    expect(await dialog.findByText(/Change the role in the list/)).toBeInTheDocument();
    await userEvent.clear(dialog.getByRole('searchbox'));
    expect(await dialog.findByText('Everybody is in this factory already.')).toBeInTheDocument();
  });

  it('lets who manages the factory give any role in it', async () => {
    open([`factories:${SUPPORT.id}:manage`]);
    await userEvent.selectOptions(await person('Tomas Lind'), 'Manager');
    await waitFor(() => expect(asked).toEqual([`${SUPPORT.id} usr_b2c840 {"role":"manager"}`]));
  });

  it('changes nothing for who may only read', async () => {
    open(['platform:grants:read'], ['read']);
    expect(await screen.findByText('Maya Chen')).toBeInTheDocument();
    expect(screen.queryByRole('combobox')).not.toBeInTheDocument();
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });
});
